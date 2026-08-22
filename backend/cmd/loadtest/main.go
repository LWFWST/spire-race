package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type authResponse struct {
	AccessToken string `json:"access_token"`
}
type result struct {
	index      int
	apiLatency time.Duration
	latency    time.Duration
	connection *websocket.Conn
	err        error
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8080", "backend base URL")
	count := flag.Int("connections", 1000, "WebSocket connections")
	concurrency := flag.Int("concurrency", 200, "parallel connection attempts")
	duration := flag.Duration("duration", 30*time.Second, "sustain duration")
	flag.Parse()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = *concurrency
	transport.MaxIdleConnsPerHost = *concurrency
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	jobs := make(chan int)
	results := make(chan result, *count)
	var workers sync.WaitGroup
	for worker := 0; worker < *concurrency; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				results <- connect(client, *base, index)
			}
		}()
	}
	go func() {
		for index := 0; index < *count; index++ {
			jobs <- index
		}
		close(jobs)
		workers.Wait()
		close(results)
	}()
	connections := make([]*websocket.Conn, 0, *count)
	latencies := make([]time.Duration, 0, *count)
	apiLatencies := make([]time.Duration, 0, *count)
	failures := 0
	for item := range results {
		if item.err != nil {
			failures++
			if failures <= 10 {
				fmt.Fprintln(os.Stderr, "connection failed:", item.err)
			}
			continue
		}
		connections = append(connections, item.connection)
		latencies = append(latencies, item.latency)
		apiLatencies = append(apiLatencies, item.apiLatency)
	}
	var heartbeatFailures atomic.Int64
	var heartbeat sync.WaitGroup
	heartbeatLatencies := make(chan time.Duration, len(connections))
	for _, connection := range connections {
		heartbeat.Add(1)
		go func(c *websocket.Conn) {
			defer heartbeat.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			started := time.Now()
			if err := wsjson.Write(ctx, c, map[string]any{"type": "heartbeat", "request_id": "load"}); err != nil {
				heartbeatFailures.Add(1)
				return
			}
			var response map[string]any
			if err := wsjson.Read(ctx, c, &response); err != nil {
				heartbeatFailures.Add(1)
				return
			}
			heartbeatLatencies <- time.Since(started)
		}(connection)
	}
	heartbeat.Wait()
	close(heartbeatLatencies)
	confirmed := make([]time.Duration, 0, len(connections))
	for latency := range heartbeatLatencies {
		confirmed = append(confirmed, latency)
	}
	time.Sleep(*duration)
	for _, connection := range connections {
		connection.CloseNow()
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	sort.Slice(apiLatencies, func(i, j int) bool { return apiLatencies[i] < apiLatencies[j] })
	sort.Slice(confirmed, func(i, j int) bool { return confirmed[i] < confirmed[j] })
	summary := map[string]any{"requested": *count, "connected": len(connections), "failures": failures, "heartbeat_failures": heartbeatFailures.Load(), "sustain_seconds": duration.Seconds(), "api_auth_p95_ms": percentile(apiLatencies, .95).Milliseconds(), "connect_p50_ms": percentile(latencies, .50).Milliseconds(), "connect_p95_ms": percentile(latencies, .95).Milliseconds(), "connect_p99_ms": percentile(latencies, .99).Milliseconds(), "realtime_ack_p95_ms": percentile(confirmed, .95).Milliseconds(), "realtime_ack_p99_ms": percentile(confirmed, .99).Milliseconds()}
	encoded, _ := json.Marshal(summary)
	fmt.Println(string(encoded))
	if failures > 0 || heartbeatFailures.Load() > 0 {
		os.Exit(1)
	}
}

func connect(client *http.Client, base string, index int) result {
	payload, _ := json.Marshal(map[string]string{"display_name": fmt.Sprintf("load-%d", index)})
	apiStarted := time.Now()
	response, err := client.Post(base+"/v1/auth/dev", "application/json", bytes.NewReader(payload))
	if err != nil {
		return result{index: index, err: err}
	}
	defer response.Body.Close()
	var auth authResponse
	if response.StatusCode != http.StatusOK {
		return result{index: index, err: fmt.Errorf("auth status %s", response.Status)}
	}
	if err = json.NewDecoder(response.Body).Decode(&auth); err != nil {
		return result{index: index, err: err}
	}
	apiLatency := time.Since(apiStarted)
	parsed, _ := url.Parse(base)
	scheme := "ws"
	if parsed.Scheme == "https" {
		scheme = "wss"
	}
	websocketURL := scheme + "://" + parsed.Host + "/v1/ws"
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+auth.AccessToken)
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	connection, _, err := websocket.Dial(ctx, websocketURL, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		return result{index: index, err: err}
	}
	var envelope map[string]any
	if err = wsjson.Read(ctx, connection, &envelope); err != nil {
		connection.CloseNow()
		return result{index: index, err: err}
	}
	return result{index: index, connection: connection, latency: time.Since(started), apiLatency: apiLatency}
}

func percentile(values []time.Duration, p float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	index := int(float64(len(values)-1) * p)
	return values[index]
}
