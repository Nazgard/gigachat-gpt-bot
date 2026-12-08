package config

import (
	"os"
	"slices"
	"testing"
)

func TestLoadAllowedUsers(t *testing.T) {
	tests := []struct {
		name string
		env  string // empty means unset
		args []string
		want []int64 // nil means Load must fail
	}{
		{name: "env list", env: "1,2", want: []int64{1, 2}},
		{name: "spaces", env: "1, 2", want: []int64{1, 2}},
		{name: "flag list", args: []string{"--AllowedUsers=1,2"}, want: []int64{1, 2}},
		{name: "flag overrides env", env: "1", args: []string{"--AllowedUsers=2"}, want: []int64{2}},
		{name: "missing"},
		{name: "not a number", env: "1,bob"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TG_BOT_KEY", "test")
			t.Setenv("GIGACHAT_KEY", "test")
			t.Setenv("ALLOWED_USERS", tt.env)
			if tt.env == "" {
				os.Unsetenv("ALLOWED_USERS")
			}

			cfg, err := Load(tt.args)
			if tt.want == nil {
				if err == nil {
					t.Fatalf("Load() succeeded with users %v, want error", cfg.AllowedUserIDs)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if !slices.Equal(cfg.AllowedUserIDs, tt.want) {
				t.Errorf("AllowedUserIDs = %v, want %v", cfg.AllowedUserIDs, tt.want)
			}
		})
	}
}
