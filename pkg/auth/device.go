package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wimwenigerkind/odoopack/pkg/httpclient"
)

const (
	clientID       = "odoopack-cli"
	deviceCodeType = "urn:ietf:params:oauth:grant-type:device_code"
	// RFC 8628 section 3.5: slow_down raises the interval by 5 seconds for good.
	slowDownStep    = 5 * time.Second
	defaultInterval = 5 * time.Second
	maxOAuthBytes   = 64 << 10
)

// DeviceCode is what the user needs to confirm a login in the browser.
type DeviceCode struct {
	UserCode                string
	VerificationURI         string
	VerificationURIComplete string
}

// DeviceFlow signs in to a registry with the OAuth 2.0 device authorization
// grant of RFC 8628.
type DeviceFlow struct {
	// BaseURL is the registry, without the /oauth path.
	BaseURL string
	Client  *http.Client
	Now     func() time.Time
	Sleep   func(ctx context.Context, d time.Duration) error
	// Prompt shows the code to the user before polling starts.
	Prompt func(DeviceCode)
}

type deviceCodeResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

type oauthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *oauthError) Error() string {
	if e.Description == "" {
		return e.Code
	}
	return e.Code + ": " + e.Description
}

// Run asks the registry for a device code, prompts the user and polls until
// the login is confirmed, denied or expired. It returns the access token.
func (f DeviceFlow) Run(ctx context.Context) (string, error) {
	base, err := url.Parse(strings.TrimRight(f.BaseURL, "/"))
	// The url ends up in messages, so it must not carry credentials.
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", errors.New("not a registry url, expected https://<host> without credentials, query or fragment")
	}
	if err := httpclient.RequireHTTPS(base, "sign in to"); err != nil {
		return "", err
	}

	var code deviceCodeResponse
	err = f.post(ctx, base.JoinPath("oauth", "device", "code"), url.Values{"client_id": {clientID}}, &code)
	var oe *oauthError
	switch {
	case errors.As(err, &oe) && oe.Code == "invalid_client":
		return "", fmt.Errorf("%s does not accept odoopack as a client (%v)", base.Redacted(), oe)
	case errors.As(err, &oe):
		return "", fmt.Errorf("%s refused to start the sign-in (%v)", base.Redacted(), oe)
	case err != nil:
		return "", err
	}
	if code.DeviceCode == "" || code.UserCode == "" || code.VerificationURI == "" || code.ExpiresIn <= 0 {
		return "", fmt.Errorf("%s answered with an incomplete device code", base.Redacted())
	}

	f.Prompt(DeviceCode{
		UserCode:                code.UserCode,
		VerificationURI:         code.VerificationURI,
		VerificationURIComplete: code.VerificationURIComplete,
	})

	interval := time.Duration(code.Interval) * time.Second
	if interval <= 0 {
		interval = defaultInterval
	}
	deadline := f.Now().Add(time.Duration(code.ExpiresIn) * time.Second)
	form := url.Values{
		"grant_type":  {deviceCodeType},
		"device_code": {code.DeviceCode},
		"client_id":   {clientID},
	}
	for {
		if err := f.Sleep(ctx, interval); err != nil {
			return "", err
		}
		if f.Now().After(deadline) {
			return "", errors.New("the code expired before the sign-in was confirmed: run odoopack login again")
		}
		var token tokenResponse
		err := f.post(ctx, base.JoinPath("oauth", "token"), form, &token)
		if errors.As(err, &oe) {
			switch oe.Code {
			case "authorization_pending":
				continue
			case "slow_down":
				interval += slowDownStep
				continue
			case "access_denied":
				return "", errors.New("the sign-in was denied in the browser")
			case "expired_token":
				return "", errors.New("the code expired before the sign-in was confirmed: run odoopack login again")
			case "invalid_client":
				return "", fmt.Errorf("%s does not accept odoopack as a client (%v)", base.Redacted(), oe)
			default:
				return "", fmt.Errorf("%s refused the sign-in (%v): run odoopack login again", base.Redacted(), oe)
			}
		}
		if err != nil {
			return "", err
		}
		if token.AccessToken == "" || !strings.EqualFold(token.TokenType, "bearer") {
			return "", fmt.Errorf("%s answered without a bearer token", base.Redacted())
		}
		return token.AccessToken, nil
	}
}

// post sends form to endpoint and decodes a 200 answer into out. An OAuth
// error answer comes back as *oauthError.
func (f DeviceFlow) post(ctx context.Context, endpoint *url.URL, form url.Values, out any) error {
	req, err := httpclient.NewFormRequest(ctx, endpoint.String(), form)
	if err != nil {
		return err
	}
	response, err := f.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	body, err := httpclient.ReadAll(response.Body, maxOAuthBytes)
	if err != nil {
		return fmt.Errorf("%s: %w", endpoint.Redacted(), err)
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	switch {
	case response.StatusCode == http.StatusOK:
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("%s: invalid answer: %w", endpoint.Redacted(), err)
		}
		return nil
	case mediaType == "application/json" && (response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnauthorized):
		var oe oauthError
		if err := json.Unmarshal(body, &oe); err == nil && oe.Code != "" {
			return &oe
		}
	case mediaType == "application/problem+json":
		var problem struct {
			Detail string `json:"detail"`
		}
		if err := json.Unmarshal(body, &problem); err == nil && problem.Detail != "" {
			return fmt.Errorf("registry %s returned %s: %s", endpoint.Redacted(), response.Status, problem.Detail)
		}
	}
	return fmt.Errorf("registry %s returned %s", endpoint.Redacted(), response.Status)
}
