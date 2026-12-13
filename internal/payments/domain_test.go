package payments

import (
	"errors"
	"testing"
)

func TestParseAndFormatMajorAmount(t *testing.T) {
	cases := []struct {
		currency string
		value    string
		minor    int64
	}{
		{"CNY", "12.34", 1234},
		{"CNY", "1.2", 120},
		{"CNY", "1", 100},
		{"JPY", "100", 100},
	}
	for _, test := range cases {
		got, err := ParseMajorAmount(test.currency, test.value)
		if err != nil || got != test.minor {
			t.Fatalf("%s %s = %d, %v; want %d", test.currency, test.value, got, err, test.minor)
		}
		if formatted := FormatMajorAmount(test.currency, test.minor); formatted != test.value &&
			!(test.currency == "CNY" && test.value == "1" && formatted == "1.00") &&
			!(test.currency == "CNY" && test.value == "1.2" && formatted == "1.20") {
			t.Fatalf("%s %d formatted = %q", test.currency, test.minor, formatted)
		}
	}
	for _, bad := range []string{"", "1.234", "-1", "1e3", "abc"} {
		if _, err := ParseMajorAmount("CNY", bad); err == nil {
			t.Fatalf("ParseMajorAmount(%q) accepted an invalid value", bad)
		}
	}
}

func TestPointsFor(t *testing.T) {
	if got := PointsFor("CNY", 1234, 10); got != 123 {
		t.Fatalf("points = %d, want 123", got)
	}
	if got := PointsFor("JPY", 100, 2); got != 200 {
		t.Fatalf("zero-decimal points = %d, want 200", got)
	}
	if got := PointsFor("CNY", 50, 10); got != 5 {
		t.Fatalf("half-unit points = %d, want 5", got)
	}
}

func TestValidateSettings(t *testing.T) {
	settings := DefaultSettings()
	if err := ValidateSettings(settings); err != nil {
		t.Fatalf("default settings should validate: %v", err)
	}
	settings.Currency = "XXX"
	if err := ValidateSettings(settings); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unknown currency error = %v", err)
	}
	settings = DefaultSettings()
	settings.VIP.Enabled = true
	settings.VIP.PriceMinor = 0
	if err := ValidateSettings(settings); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("free VIP error = %v", err)
	}
	settings.VIP.PriceMinor = 1000
	settings.VIP.Names = map[string]string{"en": "Gold"}
	if err := ValidateSettings(settings); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing zh name error = %v", err)
	}
}

func TestProviderCurrencyAndConfigured(t *testing.T) {
	if ProviderSupportsCurrency(ProviderWeChat, "USD") {
		t.Fatal("WeChat must not advertise USD")
	}
	settings := DefaultSettings()
	settings.Providers[ProviderEpay] = ProviderSettings{Enabled: true, GatewayURL: "https://pay.example.com", PID: "1"}
	if !settings.IsConfiguredProvider(ProviderEpay) {
		t.Fatal("epay with gateway and pid should be configured")
	}
	if providerConfigured(settings, map[string]string{}, ProviderEpay) {
		t.Fatal("epay without a key must not be configured")
	}
}
