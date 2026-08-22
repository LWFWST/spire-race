package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/redis/go-redis/v9"
)

type Envelope struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	Payload   any    `json:"payload,omitempty"`
}

type client struct {
	connection *websocket.Conn
	send       chan Envelope
	done       chan struct{}
	once       sync.Once
}

type distributedMessage struct {
	Origin   string   `json:"origin"`
	PlayerID string   `json:"player_id"`
	Envelope Envelope `json:"envelope"`
}

type Hub struct {
	mu          sync.RWMutex
	connections map[string]map[*client]struct{}
	nodeID      string
	redis       *redis.Client
	cancel      context.CancelFunc
}

func NewHub() *Hub {
	return &Hub{connections: make(map[string]map[*client]struct{}), nodeID: time.Now().UTC().Format("20060102T150405.000000000")}
}

func (hub *Hub) EnableRedis(ctx context.Context, redisURL string) error {
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		return err
	}
	client := redis.NewClient(options)
	if err = client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return err
	}
	subscribeContext, cancel := context.WithCancel(ctx)
	hub.redis = client
	hub.cancel = cancel
	pubsub := client.Subscribe(subscribeContext, "spire-race:realtime")
	if _, err = pubsub.Receive(subscribeContext); err != nil {
		cancel()
		_ = client.Close()
		hub.redis = nil
		return err
	}
	go func() {
		defer pubsub.Close()
		channel := pubsub.Channel(redis.WithChannelSize(4096))
		for {
			select {
			case <-subscribeContext.Done():
				return
			case message, ok := <-channel:
				if !ok {
					return
				}
				var distributed distributedMessage
				if json.Unmarshal([]byte(message.Payload), &distributed) == nil && distributed.Origin != hub.nodeID {
					hub.sendLocal(distributed.PlayerID, distributed.Envelope)
				}
			}
		}
	}()
	return nil
}

func (hub *Hub) Close() {
	if hub.cancel != nil {
		hub.cancel()
	}
	if hub.redis != nil {
		_ = hub.redis.Close()
	}
}

func (hub *Hub) Register(playerID string, connection *websocket.Conn) func() {
	registered := &client{connection: connection, send: make(chan Envelope, 256), done: make(chan struct{})}
	hub.mu.Lock()
	if hub.connections[playerID] == nil {
		hub.connections[playerID] = make(map[*client]struct{})
	}
	hub.connections[playerID][registered] = struct{}{}
	hub.mu.Unlock()
	go registered.writeLoop()
	return func() {
		hub.mu.Lock()
		delete(hub.connections[playerID], registered)
		if len(hub.connections[playerID]) == 0 {
			delete(hub.connections, playerID)
		}
		hub.mu.Unlock()
		registered.close()
	}
}

func (registered *client) close() { registered.once.Do(func() { close(registered.done) }) }
func (registered *client) writeLoop() {
	for {
		select {
		case <-registered.done:
			return
		case envelope := <-registered.send:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := wsjson.Write(ctx, registered.connection, envelope)
			cancel()
			if err != nil {
				_ = registered.connection.Close(websocket.StatusInternalError, "realtime write failed")
				registered.close()
				return
			}
		}
	}
}

func (hub *Hub) Send(playerID string, envelope Envelope) {
	hub.sendLocal(playerID, envelope)
	if hub.redis != nil {
		payload, err := json.Marshal(distributedMessage{Origin: hub.nodeID, PlayerID: playerID, Envelope: envelope})
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			err = hub.redis.Publish(ctx, "spire-race:realtime", payload).Err()
			cancel()
		}
		if err != nil {
			slog.Warn("redis realtime publish failed", "error", err)
		}
	}
}

func (hub *Hub) IsOnline(playerID string) bool {
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	return len(hub.connections[playerID]) > 0
}

func (hub *Hub) sendLocal(playerID string, envelope Envelope) {
	hub.mu.RLock()
	clients := make([]*client, 0, len(hub.connections[playerID]))
	for registered := range hub.connections[playerID] {
		clients = append(clients, registered)
	}
	hub.mu.RUnlock()
	for _, registered := range clients {
		select {
		case registered.send <- envelope:
		default:
			_ = registered.connection.Close(websocket.StatusPolicyViolation, "realtime client too slow")
			registered.close()
		}
	}
}
