package contact

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		channel   Channel
		raw, want string
	}{
		{SMS, "+905321234567", "+905321234567"},
		{SMS, "+90 (532) 123 45 67", "+905321234567"},
		{SMS, "0532 123 45 67", "+905321234567"},
		{SMS, "0090-532-123-45-67", "+905321234567"},
		{SMS, "905321234567", "+905321234567"},
		{SMS, " 532.123.45.67 ", "+905321234567"},
		{SMS, "+49 1512 3456789", "+4915123456789"},
		{Email, "ayse@example.com", "ayse@example.com"},
		{Email, " Ayse.Yilmaz+1@Example.COM ", "ayse.yilmaz+1@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := Normalize(tt.channel, tt.raw)
			if err != nil {
				t.Fatalf("Normalize: %v", err)
			}
			if got != tt.want {
				t.Errorf("Normalize = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeRejects(t *testing.T) {
	tests := map[string]struct {
		channel Channel
		raw     string
	}{
		"empty phone":            {SMS, ""},
		"short Turkish number":   {SMS, "0532 123 45"},
		"long Turkish number":    {SMS, "0532 123 45 678"},
		"letters in a phone":     {SMS, "0532 ABC 45 67"},
		"empty email":            {Email, ""},
		"no at sign":             {Email, "example.com"},
		"two addresses":          {Email, "a@example.com,b@example.com"},
		"line break in an email": {Email, "a@example.com\nBcc: b@example.com"},
		"non-ASCII email":        {Email, "İpek@example.com"},
		"unknown channel":        {"push", "a@example.com"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := Normalize(tt.channel, tt.raw); err == nil {
				t.Errorf("Normalize = %q, want an error", got)
			}
		})
	}
}
