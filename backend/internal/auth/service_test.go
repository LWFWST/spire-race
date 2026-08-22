package auth

import (
	"testing"

	"spirerace/backend/internal/store"
)

func TestAccessAndRefreshTokensAreSeparated(t *testing.T) {
	service := New("secret", "http://example.test", store.NewMemory())
	_, access, refresh := service.DevSession("player")
	claims, err := service.Verify(access)
	if err != nil || claims.Kind != "access" {
		t.Fatalf("access claims=%+v err=%v", claims, err)
	}
	if _, err := service.Refresh(access); err == nil {
		t.Fatal("access token was accepted as refresh token")
	}
	newAccess, err := service.Refresh(refresh)
	if err != nil {
		t.Fatal(err)
	}
	claims, err = service.Verify(newAccess)
	if err != nil || claims.Kind != "access" {
		t.Fatalf("refreshed claims=%+v err=%v", claims, err)
	}
}

func TestLocalDevelopmentKeyKeepsAStableAccount(t *testing.T) {
	repository := store.NewMemory()
	service := New("secret", "http://example.test", repository)
	first, _, _ := service.DevSessionForKey("测试玩家一", "device-public-key-a")
	second, _, _ := service.DevSessionForKey("新名字", "device-public-key-a")
	other, _, _ := service.DevSessionForKey("测试玩家二", "device-public-key-b")
	if first.ID != second.ID {
		t.Fatalf("same local key produced different ids: %s %s", first.ID, second.ID)
	}
	if first.ID == other.ID {
		t.Fatalf("different local keys produced the same id: %s", first.ID)
	}
	stored, err := repository.Player(first.ID)
	if err != nil || stored.DisplayName != "新名字" {
		t.Fatalf("stable account was not updated: %+v err=%v", stored, err)
	}
}
