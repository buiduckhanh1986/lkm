package jt1078_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lkmio/lkm/stream"
)

func TestGoTrackConfig(t *testing.T) {
	for _, tc := range []struct {
		name, json string
		enabled    bool
		port       int
		invalid    bool
	}{
		{"legacy", `{"jt1078":{"enable":true,"port":1078}}`, false, 2078, false},
		{"independent", `{"gotrack":{"enable":true}}`, true, 2078, false},
		{"custom", `{"gotrack":{"enable":true,"port":3078}}`, true, 3078, false},
		{"zero", `{"gotrack":{"enable":true,"port":0}}`, true, 0, true},
		{"large", `{"gotrack":{"enable":true,"port":65536}}`, true, 65536, true},
		{"overlap", `{"jt1078":{"enable":true,"port_2019":2078},"gotrack":{"enable":true}}`, true, 2078, true},
		{"disabled listener", `{"jt1078":{"port":2078},"gotrack":{"enable":true}}`, true, 2078, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.json), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := stream.LoadConfigFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDefaultConfig(c)
			if c.GoTrack.Enable != tc.enabled || c.GoTrack.Port != tc.port || (c.ValidateGoTrack() != nil) != tc.invalid {
				t.Fatalf("unexpected config %+v: %v", c.GoTrack, c.ValidateGoTrack())
			}
		})
	}
}
