package cli

import (
	"encoding/hex"
	"testing"
)

func TestGenerateShareToken(t *testing.T) {
	first, err := generateShareToken()
	if err != nil {
		t.Fatalf("generateShareToken: %v", err)
	}
	second, err := generateShareToken()
	if err != nil {
		t.Fatalf("generateShareToken: %v", err)
	}
	if len(first) != 64 {
		t.Fatalf("token length = %d", len(first))
	}
	if _, err := hex.DecodeString(first); err != nil {
		t.Fatalf("token is not hex: %v", err)
	}
	if first == second {
		t.Fatal("tokens must be unique")
	}
}
