package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr                 string
	PublicURL            string
	TokenSecret          string
	AdminToken           string
	DevAuth              bool
	SteamRelayURL        string
	SteamRelaySecret     string
	DatabaseURL          string
	RedisURL             string
	ObjectStoreURL       string
	ObjectStoreAccessKey string
	ObjectStoreSecretKey string
	ObjectStoreBucket    string
	AllowedGameVersion   string
	AllowedGameHashes    map[string]struct{}
	AllowedPCKHashes     map[string]struct{}
	AllowedModHashes     map[string]struct{}
	MatchTick            time.Duration
}

func Load() Config {
	return Config{
		Addr:                 env("SPIRE_RACE_ADDR", ":8080"),
		PublicURL:            strings.TrimRight(env("SPIRE_RACE_PUBLIC_URL", "http://127.0.0.1:8080"), "/"),
		TokenSecret:          env("SPIRE_RACE_TOKEN_SECRET", "local-development-only"),
		AdminToken:           env("SPIRE_RACE_ADMIN_TOKEN", "local-admin"),
		DevAuth:              envBool("SPIRE_RACE_DEV_AUTH", true),
		SteamRelayURL:        strings.TrimRight(os.Getenv("SPIRE_RACE_STEAM_RELAY_URL"), "/"),
		SteamRelaySecret:     os.Getenv("SPIRE_RACE_STEAM_RELAY_SECRET"),
		DatabaseURL:          os.Getenv("SPIRE_RACE_DATABASE_URL"),
		RedisURL:             os.Getenv("SPIRE_RACE_REDIS_URL"),
		ObjectStoreURL:       os.Getenv("SPIRE_RACE_OBJECT_STORE_URL"),
		ObjectStoreAccessKey: os.Getenv("SPIRE_RACE_OBJECT_STORE_ACCESS_KEY"),
		ObjectStoreSecretKey: os.Getenv("SPIRE_RACE_OBJECT_STORE_SECRET_KEY"),
		ObjectStoreBucket:    env("SPIRE_RACE_OBJECT_STORE_BUCKET", "spire-race-evidence"),
		AllowedGameVersion:   env("SPIRE_RACE_ALLOWED_GAME_VERSION", "0.111.0"),
		AllowedGameHashes:    csvSet(env("SPIRE_RACE_ALLOWED_GAME_SHA256", "0861bfa1df347538d932f22d580e75420f08082792eb914e53b4882764acdbe9")),
		AllowedPCKHashes:     csvSet(env("SPIRE_RACE_ALLOWED_PCK_SHA256", "c60f672ee7804e6aefa1e19a582fa1c80b126a7b0eef4d084d3abf110df2eab7")),
		AllowedModHashes:     csvSet(os.Getenv("SPIRE_RACE_ALLOWED_MOD_SHA256")),
		MatchTick:            time.Second,
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func csvSet(value string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, item := range strings.Split(value, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" {
			result[item] = struct{}{}
		}
	}
	return result
}
