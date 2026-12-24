package payments

import (
	"errors"
	"strings"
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

func TestVIPPlansNormalizeAndValidate(t *testing.T) {
	settings := DefaultSettings()
	settings.VIPPlans = []VIPPlan{
		{ID: "month", Enabled: true, PriceMinor: 1000, DurationDays: 30,
			Names: map[string]string{"zh-CN": "月卡"}, Icon: "sparkle", Color: "#8b5cf6"},
		{ID: "year", Enabled: true, PriceMinor: 10000, DurationDays: 365,
			Names: map[string]string{"zh-CN": "年卡"}, Icon: "credit-card", Color: "#0ea5e9"},
	}
	normalized := NormalizeSettings(settings)
	if len(normalized.VIPPlans) != 2 || normalized.VIP.ID != "month" {
		t.Fatalf("normalized plans = %#v", normalized.VIPPlans)
	}
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("valid plans rejected: %v", err)
	}
	if _, ok := normalized.VIPPlanByID("year"); !ok {
		t.Fatal("year plan not found")
	}
	duplicate := normalized
	duplicate.VIPPlans = []VIPPlan{normalized.VIPPlans[0], normalized.VIPPlans[0]}
	if err := ValidateSettings(duplicate); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate plan error = %v", err)
	}
	legacy := DefaultSettings()
	legacy.VIP.Enabled = true
	legacy.VIP.PriceMinor = 500
	legacy.VIP.Names = map[string]string{"zh-CN": "会员"}
	legacyPlans := NormalizeSettings(legacy).VIPPlans
	if len(legacyPlans) != 1 || legacyPlans[0].ID != "default" {
		t.Fatalf("legacy VIP was not projected: %#v", legacyPlans)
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

func TestWeChatPaymentSceneValidation(t *testing.T) {
	for _, scene := range []string{WeChatSceneJSAPI, WeChatSceneH5, WeChatSceneNative} {
		settings := DefaultSettings()
		settings.Providers[ProviderWeChat] = ProviderSettings{WeChatScene: " " + strings.ToUpper(scene) + " "}
		normalized := NormalizeSettings(settings)
		if got := normalized.Providers[ProviderWeChat].WeChatScene; got != scene {
			t.Fatalf("normalized scene = %q, want %q", got, scene)
		}
		if err := ValidateSettings(normalized); err != nil {
			t.Fatalf("valid scene %q rejected: %v", scene, err)
		}
	}
	settings := DefaultSettings()
	settings.Providers[ProviderWeChat] = ProviderSettings{WeChatScene: "wap"}
	if err := ValidateSettings(NormalizeSettings(settings)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid WeChat scene error = %v", err)
	}
}

func TestPaymentInterfaceOptionSettingsValidation(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderAlipay] = ProviderSettings{
		AlipayScene:     " WAP ",
		ImageURL:        " https://cdn.example.com/pay.png ",
		AlipayWAPDomain: " m.example.com ",
		AlipayStoreID:   " store-1 ",
	}
	normalized := NormalizeSettings(settings)
	alipay := normalized.Providers[ProviderAlipay]
	if alipay.AlipayScene != "wap" || alipay.ImageURL != "https://cdn.example.com/pay.png" ||
		alipay.AlipayWAPDomain != "m.example.com" || alipay.AlipayStoreID != "store-1" {
		t.Fatalf("normalized Alipay interface = %#v", alipay)
	}
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("valid interface options rejected: %v", err)
	}
	settings.Providers[ProviderAlipay] = ProviderSettings{AlipayScene: "invalid"}
	if err := ValidateSettings(NormalizeSettings(settings)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid Alipay scene error = %v", err)
	}
}

func TestNormalizeCollapsesLegacyStripeDebitAndCreditInterfaces(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderStripe] = ProviderSettings{Enabled: true}
	settings.PaymentInterfaces = []PaymentInterface{
		{ID: "stripe-debit", Provider: ProviderStripe, Option: "debit"},
		{ID: "wechat-jsapi", Provider: ProviderWeChat, Option: WeChatSceneJSAPI},
		{ID: "stripe-credit", Provider: ProviderStripe, Option: "credit", ImageURL: "https://cdn.example.com/card.png"},
	}
	normalized := NormalizeSettings(settings)
	count := 0
	for _, item := range normalized.PaymentInterfaces {
		if item.Provider != ProviderStripe {
			continue
		}
		count++
		if item.ID != "stripe-debit" || item.Option != "" || item.Algorithm != "" || item.ImageURL != "https://cdn.example.com/card.png" {
			t.Fatalf("merged Stripe interface = %#v", item)
		}
	}
	if count != 1 {
		t.Fatalf("Stripe interface count = %d, want 1", count)
	}
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("merged Stripe interface rejected: %v", err)
	}
	invalid := normalized
	invalid.PaymentInterfaces = append([]PaymentInterface{}, normalized.PaymentInterfaces...)
	invalid.PaymentInterfaces = append(invalid.PaymentInterfaces, PaymentInterface{
		ID: "stripe-with-payment-method", Provider: ProviderStripe, Option: "credit",
	})
	if err := ValidateSettings(invalid); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("legacy Stripe payment-method option error = %v", err)
	}
}

func TestPaymentInterfaceRecordsAllowSameProviderWithDifferentOptions(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderWeChat] = ProviderSettings{Enabled: true}
	settings.PaymentInterfaces = []PaymentInterface{
		{ID: "wechat-jsapi", Provider: ProviderWeChat, Option: WeChatSceneJSAPI},
		{ID: "wechat-h5", Provider: ProviderWeChat, Option: WeChatSceneH5},
		{ID: "wechat-native", Provider: ProviderWeChat, Option: WeChatSceneNative},
		{ID: "alipay-wap", Provider: ProviderAlipay, Option: "wap"},
		{ID: "stripe-card", Provider: ProviderStripe},
		{ID: "epay-qqpay", Provider: ProviderEpay, Option: "qqpay"},
	}
	normalized := NormalizeSettings(settings)
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("same provider with different options was rejected: %v", err)
	}
	scenes := normalized.effectiveWeChatScenes()
	if len(scenes) != 3 || scenes[0] != WeChatSceneJSAPI || scenes[1] != WeChatSceneH5 || scenes[2] != WeChatSceneNative {
		t.Fatalf("effective WeChat scenes = %#v", scenes)
	}

	duplicate := normalized
	duplicate.PaymentInterfaces = append([]PaymentInterface{}, normalized.PaymentInterfaces...)
	duplicate.PaymentInterfaces = append(duplicate.PaymentInterfaces, PaymentInterface{
		ID: "wechat-jsapi-again", Provider: ProviderWeChat, Option: WeChatSceneJSAPI,
	})
	if err := ValidateSettings(duplicate); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate provider option error = %v", err)
	}
	duplicate = normalized
	duplicate.PaymentInterfaces = append([]PaymentInterface{}, normalized.PaymentInterfaces...)
	duplicate.PaymentInterfaces = append(duplicate.PaymentInterfaces, PaymentInterface{
		ID: "wechat-jsapi", Provider: ProviderWeChat, Option: "bad",
	})
	if err := ValidateSettings(duplicate); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate interface id error = %v", err)
	}
}

func TestEpayV1AndV2InterfaceSupportsMultipleMethods(t *testing.T) {
	for _, algorithm := range []string{EpayAlgorithmV1, EpayAlgorithmV2} {
		settings := DefaultSettings()
		settings.Providers[ProviderEpay] = ProviderSettings{
			Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001", EpayAlgorithm: algorithm,
		}
		settings.PaymentInterfaces = []PaymentInterface{{
			ID: "epay-multi", Provider: ProviderEpay, Algorithm: algorithm,
			Options: []string{" WXPAY ", "alipay"},
		}}
		normalized := NormalizeSettings(settings)
		item := normalized.PaymentInterfaces[0]
		if len(item.Options) != 2 || item.Options[0] != "wxpay" || item.Options[1] != "alipay" || item.Algorithm != algorithm {
			t.Fatalf("%s normalized options = %#v", algorithm, item)
		}
		if normalized.Providers[ProviderEpay].CardType != "" {
			t.Fatalf("%s multi-method Epay must omit type for the aggregate cashier, got %q", algorithm, normalized.Providers[ProviderEpay].CardType)
		}
		if err := ValidateSettings(normalized); err != nil {
			t.Fatalf("%s multi-method Epay rejected: %v", algorithm, err)
		}
	}

	// A single selected method keeps the direct channel, and legacy single-option
	// records are read as a one-item list.
	settings := DefaultSettings()
	settings.Providers[ProviderEpay] = ProviderSettings{Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001"}
	settings.PaymentInterfaces = []PaymentInterface{{ID: "epay-one", Provider: ProviderEpay, Option: " qqpay "}}
	normalized := NormalizeSettings(settings)
	if len(normalized.PaymentInterfaces[0].Options) != 1 || normalized.PaymentInterfaces[0].Options[0] != "qqpay" ||
		normalized.Providers[ProviderEpay].CardType != "qqpay" {
		t.Fatalf("single Epay option normalization = %#v / %#v", normalized.PaymentInterfaces[0], normalized.Providers[ProviderEpay])
	}
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("single Epay option rejected: %v", err)
	}

	invalid := normalized
	invalid.PaymentInterfaces = []PaymentInterface{{ID: "epay-invalid", Provider: ProviderEpay, Options: []string{"wxpay", "bank"}}}
	if err := ValidateSettings(invalid); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid Epay method error = %v", err)
	}
}
