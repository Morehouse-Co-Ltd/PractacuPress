package payments

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// WeChat Pay APIv3 protocol constants.
const (
	wechatSignatureType     = "WECHATPAY2-SHA256-RSA2048"
	wechatResponseClockSkew = 5 * time.Minute
	wechatUserAgent         = "PractacuPress-WeChatPay/1.0"
	wechatAcceptedRetries   = 2
	wechatAcceptedRetryWait = 500 * time.Millisecond
)

// wechatAPIDetail is the structured `detail` object APIv3 returns alongside
// PARAM_ERROR and INVALID_REQUEST responses.
type wechatAPIDetail struct {
	Field    string `json:"field"`
	Value    any    `json:"value"`
	Issue    string `json:"issue"`
	Location string `json:"location"`
}

// wechatAPIError is the structured error body of an APIv3 response.
type wechatAPIError struct {
	Code    string           `json:"code"`
	Message string           `json:"message"`
	Detail  *wechatAPIDetail `json:"detail"`
}

func (e wechatAPIError) text() string {
	text := strings.TrimSpace(e.Code)
	if message := strings.TrimSpace(e.Message); message != "" {
		if text != "" {
			text += ": "
		}
		text += message
	}
	if e.Detail != nil {
		parts := make([]string, 0, 4)
		if value := strings.TrimSpace(e.Detail.Field); value != "" {
			parts = append(parts, "field="+value)
		}
		if e.Detail.Value != nil {
			if value := strings.TrimSpace(fmt.Sprint(e.Detail.Value)); value != "" {
				parts = append(parts, "value="+value)
			}
		}
		if value := strings.TrimSpace(e.Detail.Issue); value != "" {
			parts = append(parts, "issue="+value)
		}
		if value := strings.TrimSpace(e.Detail.Location); value != "" {
			parts = append(parts, "location="+value)
		}
		if len(parts) > 0 {
			if text != "" {
				text += " "
			}
			text += "(" + strings.Join(parts, " ") + ")"
		}
	}
	return text
}

// wechatPrivateKey loads the merchant API certificate private key used to sign
// every APIv3 request. Bare base64 and PKCS#1/PKCS#8 PEM are all accepted.
func wechatPrivateKey(cfg ProviderConfig) (*rsa.PrivateKey, error) {
	return rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
}

// wechatAuthorization builds the request headers defined by APIv3. The
// signature covers the HTTP method, URL path and query, timestamp, nonce and
// the exact body bytes, one per line, using SHA256-RSA and the merchant API
// certificate private key.
func wechatAuthorization(method, pathWithQuery string, body []byte, key *rsa.PrivateKey, cfg ProviderConfig) (map[string]string, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonceStr, err := nonce()
	if err != nil {
		return nil, err
	}
	message := method + "\n" + pathWithQuery + "\n" + timestamp + "\n" + nonceStr + "\n" + string(body) + "\n"
	signature, err := signRSA2(key, message)
	if err != nil {
		return nil, err
	}
	authorization := fmt.Sprintf(
		`%s mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		wechatSignatureType, cfg.Settings.MchID, nonceStr, signature, timestamp, cfg.Settings.SerialNo,
	)
	headers := map[string]string{
		"Authorization":   authorization,
		"Accept":          "application/json",
		"Accept-Language": "zh-CN",
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	if value := strings.TrimSpace(cfg.Settings.WeChatPublicKeyID); value != "" {
		// In WeChat Pay public key mode this tells WeChat which public key
		// signs its response. It is not the merchant certificate serial number
		// used inside Authorization.
		headers["Wechatpay-Serial"] = value
	}
	return headers, nil
}

// request signs the exact path/query and body, sends the request and verifies
// WeChat's response signature before returning the body. It also returns the
// Request-ID response header requested by the APIv3 guide.
//
// APIv3 answers 202 Accepted when the request was accepted but not processed
// yet. The guide asks the caller to repeat the request with the same
// parameters; that retry is bounded by wechatAcceptedRetries.
func (p *wechatProvider) request(
	ctx context.Context,
	method, pathWithQuery string,
	body []byte,
	privateKey *rsa.PrivateKey,
	cfg ProviderConfig,
) ([]byte, int, string, error) {
	for attempt := 0; ; attempt++ {
		responseBody, status, requestID, err := p.sendAPIv3Request(ctx, method, pathWithQuery, body, privateKey, cfg)
		if err != nil {
			return nil, status, requestID, err
		}
		if status == http.StatusAccepted && attempt < wechatAcceptedRetries {
			if p.logger != nil {
				p.logger.Info("wechat pay api request accepted; retrying",
					"request_id", requestID, "method", method, "attempt", attempt+1)
			}
			if err := waitForWeChatRetry(ctx, wechatAcceptedRetryWait); err != nil {
				return nil, status, requestID, providerError(ProviderWeChat, err)
			}
			continue
		}
		return responseBody, status, requestID, nil
	}
}

// sendAPIv3Request performs one signed request/response round trip. Every
// attempt gets a fresh timestamp and nonce because the Authorization header is
// part of the signed request.
func (p *wechatProvider) sendAPIv3Request(
	ctx context.Context,
	method, pathWithQuery string,
	body []byte,
	privateKey *rsa.PrivateKey,
	cfg ProviderConfig,
) ([]byte, int, string, error) {
	headers, err := wechatAuthorization(method, pathWithQuery, body, privateKey, cfg)
	if err != nil {
		return nil, 0, "", err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, p.base+pathWithQuery, reader)
	if err != nil {
		return nil, 0, "", err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	// APIv3 may reject requests without a User-Agent.
	request.Header.Set("User-Agent", wechatUserAgent)
	response, err := p.client.Do(request)
	if err != nil {
		return nil, 0, "", providerError(ProviderWeChat, err)
	}
	defer response.Body.Close()
	requestID := strings.TrimSpace(response.Header.Get("Request-ID"))
	responseBody, err := readLimited(response.Body)
	if err != nil {
		return nil, response.StatusCode, requestID, err
	}
	if err := wechatVerifySignature(response.Header, responseBody, cfg, time.Now()); err != nil {
		if p.logger != nil {
			p.logger.Warn("wechat pay api response signature rejected",
				"request_id", requestID, "status", response.StatusCode, "method", method)
		}
		return nil, response.StatusCode, requestID, err
	}
	if p.logger != nil {
		args := []any{"request_id", requestID, "status", response.StatusCode, "method", method}
		if response.StatusCode >= http.StatusMultipleChoices {
			p.logger.Warn("wechat pay api response", args...)
		} else {
			p.logger.Debug("wechat pay api response", args...)
		}
	}
	return responseBody, response.StatusCode, requestID, nil
}

func waitForWeChatRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// wechatAcceptResponse turns a non-2xx APIv3 response into an error carrying
// the structured code, message, field detail and Request-ID.
func wechatAcceptResponse(status int, body []byte, requestID string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	var apiError wechatAPIError
	_ = json.Unmarshal(body, &apiError)
	detail := apiError.text()
	if requestID != "" {
		if detail != "" {
			detail += " "
		}
		detail += "(Request-ID: " + requestID + ")"
	}
	if detail == "" {
		return fmt.Errorf("%w: wechat status %d", ErrProvider, status)
	}
	return fmt.Errorf("%w: wechat status %d: %s", ErrProvider, status, detail)
}

// wechatVerifySignature verifies the Wechatpay-* headers over the exact raw
// body. APIv3 supports two response-signing credentials, both configured in
// platform_public_key:
//
//   - WeChat Pay public key mode (recommended): a PEM public key. When
//     wechat_public_key_id is configured, Wechatpay-Serial must equal it.
//   - Platform certificate mode: an X.509 PEM certificate. Wechatpay-Serial
//     must equal the certificate's serial number.
func wechatVerifySignature(headers http.Header, body []byte, cfg ProviderConfig, now time.Time) error {
	timestamp := strings.TrimSpace(headers.Get("Wechatpay-Timestamp"))
	nonceValue := strings.TrimSpace(headers.Get("Wechatpay-Nonce"))
	signature := strings.TrimSpace(headers.Get("Wechatpay-Signature"))
	serial := strings.TrimSpace(headers.Get("Wechatpay-Serial"))
	if timestamp == "" || nonceValue == "" || signature == "" || serial == "" {
		return ErrSignature
	}
	if value := strings.TrimSpace(headers.Get("Wechatpay-Signature-Type")); value != "" && value != wechatSignatureType {
		return ErrSignature
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrSignature
	}
	delta := now.Unix() - seconds
	if delta > int64(wechatResponseClockSkew/time.Second) || delta < -int64(wechatResponseClockSkew/time.Second) {
		return ErrSignature
	}
	publicKey, certificate, err := wechatVerificationCredential(cfg)
	if err != nil {
		return err
	}
	if certificate != nil {
		expected := normalizeWeChatSerial(certificate.SerialNumber.Text(16))
		if normalizeWeChatSerial(serial) != expected {
			return ErrSignature
		}
	} else if expected := strings.TrimSpace(cfg.Settings.WeChatPublicKeyID); expected != "" &&
		!strings.EqualFold(serial, expected) {
		return ErrSignature
	}
	message := timestamp + "\n" + nonceValue + "\n" + string(body) + "\n"
	return verifyRSA2(publicKey, message, signature)
}

// wechatVerificationCredential resolves platform_public_key into either a WeChat
// Pay public key or a platform certificate. rsaPublicKeyFromPEM already
// understands both PEM forms; the certificate is also returned so its serial
// number can be checked against Wechatpay-Serial.
func wechatVerificationCredential(cfg ProviderConfig) (*rsa.PublicKey, *x509.Certificate, error) {
	raw := ensurePEM(cfg.Secrets["platform_public_key"], "PUBLIC KEY")
	if certificate := wechatPEMCertificate(raw); certificate != nil {
		publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, nil, fmt.Errorf("%w: wechat platform certificate is not RSA", ErrNotConfigured)
		}
		return publicKey, certificate, nil
	}
	publicKey, err := rsaPublicKeyFromPEM(raw)
	if err != nil {
		return nil, nil, err
	}
	return publicKey, nil, nil
}

func wechatPEMCertificate(value string) *x509.Certificate {
	rest := []byte(value)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		return certificate
	}
}

func normalizeWeChatSerial(serial string) string {
	return strings.TrimLeft(strings.ToUpper(strings.TrimSpace(serial)), "0")
}

// wechatDecrypt decrypts an APIv3 notification resource with AES-256-GCM and
// the merchant APIv3 key.
func wechatDecrypt(ciphertext, nonce, associatedData, apiV3Key string) ([]byte, error) {
	key := []byte(strings.TrimSpace(apiV3Key))
	if len(key) != 32 {
		return nil, fmt.Errorf("%w: wechat api_v3_key must be 32 bytes", ErrNotConfigured)
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: wechat resource ciphertext is not base64", ErrProvider)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, []byte(nonce), raw, []byte(associatedData))
	if err != nil {
		return nil, ErrSignature
	}
	return plain, nil
}
