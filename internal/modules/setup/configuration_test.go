package setup

import (
	"fmt"
	"testing"
)

func TestDefaultConfigurationValid(t *testing.T) {
	cfg := DefaultConfiguration("Kairo Community")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Categories) != 5 || len(cfg.Roles) != 9 {
		t.Fatalf("unexpected starter layout: %d categories, %d roles", len(cfg.Categories), len(cfg.Roles))
	}
}

func TestConfigurationRejectsExcessiveChannelCount(t *testing.T) {
	cfg := DefaultConfiguration("Kairo")
	for i := 0; i < 100; i++ {
		cfg.Categories[0].Channels = append(cfg.Categories[0].Channels, Channel{Name: fmt.Sprintf("extra-%d", i), Type: 0})
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected channel count validation failure")
	}
}
