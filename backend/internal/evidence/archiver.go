package evidence

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"spirerace/backend/internal/domain"
)

type job struct {
	playerID, idempotency string
	events                []domain.TelemetryEvent
}

type Archiver struct {
	client  *minio.Client
	bucket  string
	queue   chan job
	cancel  context.CancelFunc
	workers sync.WaitGroup
}

func New(ctx context.Context, endpoint, accessKey, secretKey, bucket string) (*Archiver, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if parsed.Host == "" {
		return nil, errors.New("object store URL requires a host")
	}
	client, err := minio.New(parsed.Host, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: parsed.Scheme == "https", Region: "ap-east-1"})
	if err != nil {
		return nil, err
	}
	if bucket == "" {
		bucket = "spire-race-evidence"
	}
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		if err = client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: "ap-east-1"}); err != nil {
			return nil, err
		}
	}
	workerContext, cancel := context.WithCancel(ctx)
	archiver := &Archiver{client: client, bucket: bucket, queue: make(chan job, 4096), cancel: cancel}
	for i := 0; i < 4; i++ {
		archiver.workers.Add(1)
		go archiver.run(workerContext)
	}
	return archiver, nil
}

func (archiver *Archiver) Enqueue(playerID, idempotency string, events []domain.TelemetryEvent) error {
	copyEvents := append([]domain.TelemetryEvent(nil), events...)
	select {
	case archiver.queue <- job{playerID: playerID, idempotency: idempotency, events: copyEvents}:
		return nil
	default:
		return errors.New("evidence archive queue is full")
	}
}
func (archiver *Archiver) Close() { archiver.cancel(); archiver.workers.Wait() }

func (archiver *Archiver) run(ctx context.Context) {
	defer archiver.workers.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case item := <-archiver.queue:
			_ = archiver.upload(ctx, item)
		}
	}
}
func (archiver *Archiver) upload(ctx context.Context, item job) error {
	if len(item.events) == 0 {
		return nil
	}
	var buffer bytes.Buffer
	gzipWriter, _ := gzip.NewWriterLevel(&buffer, gzip.BestSpeed)
	encoder := json.NewEncoder(gzipWriter)
	if err := encoder.Encode(item.events); err != nil {
		return err
	}
	if err := gzipWriter.Close(); err != nil {
		return err
	}
	matchID := safe(item.events[0].MatchID)
	objectName := path.Join("matches", matchID, safe(item.playerID), fmt.Sprintf("%020d-%s.json.gz", item.events[0].Sequence, safe(item.idempotency)))
	_, err := archiver.client.PutObject(ctx, archiver.bucket, objectName, bytes.NewReader(buffer.Bytes()), int64(buffer.Len()), minio.PutObjectOptions{ContentType: "application/json", ContentEncoding: "gzip", UserMetadata: map[string]string{"match-id": item.events[0].MatchID, "player-id": item.playerID, "archived-at": time.Now().UTC().Format(time.RFC3339Nano)}})
	return err
}
func safe(value string) string {
	value = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, value)
	if len(value) > 128 {
		return value[:128]
	}
	return value
}
