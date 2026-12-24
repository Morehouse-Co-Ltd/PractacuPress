package paymentstore_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/payments"
)

func TestWeChatJSAPIRequiresOfficialAccountSecret(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.NotifyBaseURL = "https://site.example.com"
	settings.Providers[payments.ProviderWeChat] = payments.ProviderSettings{
		Enabled: true, AppID: "wx_app", MchID: "mch_1", SerialNo: "serial_1",
		WeChatScene: payments.WeChatSceneJSAPI,
	}
	saved, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets: map[string]string{
			"wechat.private_key":         "private-key",
			"wechat.api_v3_key":          "0123456789abcdef0123456789abcdef",
			"wechat.platform_public_key": "wechat-pay-public-key",
		},
	}, "")
	require.NoError(t, err)

	// A half-configured JSAPI product must not be advertised to the checkout,
	// because without AppSecret the payer OpenID can never be obtained.
	options, err := service.Options(ctx, actor.SiteID)
	require.NoError(t, err)
	require.Empty(t, options.WeChatScenes)
	require.False(t, options.WeChatJSAPIEnabled)
	require.Empty(t, options.Providers)
	_, err = service.WeChatOAuthStart(ctx, actor, "/me/wallet", "https://site.example.com")
	require.ErrorIs(t, err, payments.ErrNotConfigured)

	// Once both the merchant credentials and the Official Account AppSecret are
	// present, JSAPI is offered and OAuth is built from the same AppID.
	saved, err = service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings:         saved.Settings,
		Secrets:          map[string]string{"wechat.app_secret": "official-account-secret"},
		ExpectedRevision: saved.Revision,
	}, "")
	require.NoError(t, err)
	options, err = service.Options(ctx, actor.SiteID)
	require.NoError(t, err)
	require.Equal(t, []string{payments.WeChatSceneJSAPI}, options.WeChatScenes)
	require.True(t, options.WeChatJSAPIEnabled)
	require.Len(t, options.Providers, 1)
	require.Equal(t, payments.ProviderWeChat, options.Providers[0].ID)

	start, err := service.WeChatOAuthStart(ctx, actor, "/me/wallet", "https://site.example.com")
	require.NoError(t, err)
	parsed, err := url.Parse(start)
	require.NoError(t, err)
	require.Equal(t, "open.weixin.qq.com", parsed.Host)
	query := parsed.Query()
	require.Equal(t, "wx_app", query.Get("appid"))
	require.Equal(t, "https://site.example.com/api/v1/payments/wechat/oauth/callback", query.Get("redirect_uri"))
	require.Equal(t, "snsapi_base", query.Get("scope"))
	require.Equal(t, "code", query.Get("response_type"))
	require.NotEmpty(t, query.Get("state"))
}

func TestWeChatH5RejectsIncompatibleBrowserBeforeCallingGateway(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.Providers[payments.ProviderWeChat] = payments.ProviderSettings{
		Enabled: true, AppID: "wx_app", MchID: "mch_1", SerialNo: "serial_1",
		WeChatScene: payments.WeChatSceneH5, WeChatH5Domain: "pay.example.com",
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets: map[string]string{
			"wechat.private_key":         "private-key",
			"wechat.api_v3_key":          "0123456789abcdef0123456789abcdef",
			"wechat.platform_public_key": "wechat-pay-public-key",
		},
	}, "")
	require.NoError(t, err)
	for _, ua := range []string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148 MicroMessenger/8.0",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/124.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 Mobile Safari/537.36",
	} {
		_, _, err = service.CreateRecharge(ctx, actor, payments.RechargeInput{
			AmountMinor: 1000, Provider: payments.ProviderWeChat, Scene: payments.WeChatSceneH5,
			PayerIP: "203.0.113.5", UserAgent: ua, BaseURL: "https://pay.example.com",
		})
		require.ErrorIs(t, err, payments.ErrWeChatSceneUnsupported, ua)
	}
}
