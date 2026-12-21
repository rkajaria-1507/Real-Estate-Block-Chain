package config

import (
	"strings"
	"testing"
)

func TestBillingConfig(t *testing.T) {
	secret := strings.Repeat("s", 32)
	for name, tc := range map[string]struct {
		env  map[string]string
		want string // "" = accepted
	}{
		"defaults":            {nil, ""},
		"credits":             {map[string]string{"BILLING_POLICY": "credits", "CREDITS_PER_UNLOCK": "3"}, ""},
		"unknown policy":      {map[string]string{"BILLING_POLICY": "subscription"}, "BILLING_POLICY must be"},
		"negative price":      {map[string]string{"CREDITS_PER_UNLOCK": "-1"}, "CREDITS_PER_UNLOCK"},
		"stub in production":  {map[string]string{"PAYMENT_PROVIDER": "stub", "PAYMENT_WEBHOOK_SECRET": secret}, "not allowed in production"},
		"unknown provider":    {map[string]string{"PAYMENT_PROVIDER": "paypal"}, "PAYMENT_PROVIDER must be"},
		"stub short secret":   {map[string]string{"APP_ENV": "development", "PAYMENT_PROVIDER": "stub", "PAYMENT_WEBHOOK_SECRET": "short"}, "at least 32"},
		"stub in development": {map[string]string{"APP_ENV": "development", "PAYMENT_PROVIDER": "stub", "PAYMENT_WEBHOOK_SECRET": secret}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			production(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			switch {
			case tc.want == "" && err != nil && !strings.Contains(err.Error(), "anchor") && tc.env["APP_ENV"] == "":
				t.Fatalf("unexpected error: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
			if tc.want == "" && err != nil && tc.env["APP_ENV"] == "development" && strings.Contains(err.Error(), "PAYMENT") {
				t.Fatalf("payment settings rejected: %v", err)
			}
		})
	}
}
