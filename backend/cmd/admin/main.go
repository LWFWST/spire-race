package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: spire-race-admin <command> [arguments]")
		os.Exit(2)
	}
	baseURL := env("SPIRE_RACE_PUBLIC_URL", "http://127.0.0.1:8080")
	adminToken := env("SPIRE_RACE_ADMIN_TOKEN", "local-admin")
	command := os.Args[1]
	path, body, method := "", []byte("{}"), http.MethodPost
	require := func(index int) string {
		if len(os.Args) <= index {
			fmt.Fprintln(os.Stderr, "missing argument for", command)
			os.Exit(2)
		}
		return os.Args[index]
	}
	switch command {
	case "verify-match":
		path = "/v1/admin/matches/" + require(2) + "/verify"
	case "invalidate-match":
		path = "/v1/admin/matches/" + require(2) + "/invalidate"
	case "evidence":
		path = "/v1/admin/matches/" + require(2) + "/evidence"
		method = http.MethodGet
	case "approve-cosmetic":
		path = "/v1/admin/cosmetics/" + require(2) + "/approve"
	case "ban-player":
		path = "/v1/admin/players/" + require(2) + "/ban"
		if len(os.Args) > 3 {
			body = []byte(`{"hours":` + os.Args[3] + `}`)
		}
	case "unban-player":
		path = "/v1/admin/players/" + require(2) + "/unban"
	case "adjust-rating":
		path = "/v1/admin/ratings/" + require(2) + "/adjust"
		delta := require(6)
		body, _ = json.Marshal(map[string]any{"season_id": require(3), "scope": require(4), "hero_id": require(5), "delta": json.Number(delta)})
	case "list-appeals":
		path = "/v1/admin/appeals"
		method = http.MethodGet
		if len(os.Args) > 2 {
			path += "?status=" + os.Args[2]
		}
	case "resolve-appeal":
		path = "/v1/admin/appeals/" + require(2) + "/resolve"
		body, _ = json.Marshal(map[string]string{"status": require(3)})
	default:
		fmt.Fprintln(os.Stderr, "unknown command:", command)
		os.Exit(2)
	}
	request, _ := http.NewRequest(method, baseURL+path, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Admin-Token", adminToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		panic(err)
	}
	defer response.Body.Close()
	fmt.Println(response.Status)
	payload, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if len(payload) > 0 {
		fmt.Println(string(payload))
	}
	if response.StatusCode >= 300 {
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
