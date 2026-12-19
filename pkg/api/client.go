package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/query"
	"github.com/loopie/cli/pkg/sqlguard"
)

const maxResponseBytes = 32 * 1024 * 1024 // 32MB

type APIClient struct {
	BaseURL           string
	Secret            string
	CredentialSource  string
	AccountEmail      string
	DeviceStatus      string
	AllowInsecureHTTP bool
	HTTPClient        *http.Client
}

// ValidateBaseURL verifies API BaseURL transport safety: allows https and loopback http by default, refusing plaintext credentials to remote hosts.
func ValidateBaseURL(rawURL string, allowInsecureHTTP bool) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return exitcode.NewInvalidArgs("API base URL cannot be empty.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" {
		return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid API base URL %q: expected an absolute URL with scheme and host.", rawURL))
	}

	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "https":
		return nil
	case "http":
		host := strings.ToLower(parsed.Hostname())
		ip := net.ParseIP(host)
		if host == "127.0.0.1" || host == "localhost" || host == "::1" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
		if allowInsecureHTTP || os.Getenv("LOOPIE_ALLOW_INSECURE_HTTP") == "1" {
			return nil
		}
		return exitcode.NewInvalidArgs(fmt.Sprintf(
			"Refusing plaintext HTTP base URL %q for non-loopback host %q. Use HTTPS, or set --allow-insecure-http / LOOPIE_ALLOW_INSECURE_HTTP=1 to override.",
			rawURL, host,
		))
	default:
		return exitcode.NewInvalidArgs(fmt.Sprintf("Unsupported URL scheme %q in base URL %q. Only https (or loopback http) is permitted.", parsed.Scheme, rawURL))
	}
}

func NewClient(baseURL, secret string) *APIClient {
	if baseURL == "" {
		baseURL = config.DEFAULT_API_URL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	c := &APIClient{
		BaseURL: baseURL,
		Secret:  secret,
	}
	c.HTTPClient = &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			// Never allow HTTPS -> non-loopback HTTP protocol downgrade on redirect, even if AllowInsecureHTTP is set.
			allowInsecure := c.AllowInsecureHTTP
			for _, prev := range via {
				if prev.URL != nil && strings.EqualFold(prev.URL.Scheme, "https") {
					allowInsecure = false
					break
				}
			}
			return ValidateBaseURL(req.URL.String(), allowInsecure)
		},
	}
	return c
}

func isOptimisticPromoEligiblePath(reqPath string) bool {
	cleanPath := reqPath
	if idx := strings.Index(cleanPath, "?"); idx >= 0 {
		cleanPath = cleanPath[:idx]
	}
	switch cleanPath {
	case "/api/health", "/api/connect", "/api/me", "/api/auth/email/start", "/api/auth/email-status":
		return false
	default:
		return true
	}
}

// verifyDeviceTokenAuthenticated confirms server-side authentication via /api/me before optimistic promotion, preventing unactivated tokens from being marked approved.
func (c *APIClient) verifyDeviceTokenAuthenticated() bool {
	probe := *c
	probe.CredentialSource = ""
	probe.DeviceStatus = ""
	meResp, err := probe.Me(5 * time.Second)
	if err != nil || meResp == nil {
		return false
	}
	authenticated, ok := meResp["authenticated"].(bool)
	return ok && authenticated
}

func (c *APIClient) Request(method, path string, body interface{}, customTimeout ...time.Duration) ([]byte, error) {
	_, respData, err := c.requestWithStatus(method, path, body, customTimeout...)
	return respData, err
}

func (c *APIClient) requestWithStatus(method, path string, body interface{}, customTimeout ...time.Duration) (int, []byte, error) {
	if err := ValidateBaseURL(c.BaseURL, c.AllowInsecureHTTP); err != nil {
		return 0, nil, err
	}
	fullURL := c.BaseURL + path
	var reqBody io.Reader
	if body != nil {
		switch v := body.(type) {
		case []byte:
			reqBody = bytes.NewReader(v)
		case string:
			reqBody = strings.NewReader(v)
		default:
			data, err := json.Marshal(v)
			if err != nil {
				return 0, nil, exitcode.NewInvalidArgs(fmt.Sprintf("Failed to encode request body: %v", err))
			}
			reqBody = bytes.NewReader(data)
		}
	}

	var effectiveTimeout time.Duration
	noTimeout := false
	if len(customTimeout) > 0 {
		if customTimeout[0] < 0 {
			noTimeout = true
		} else if customTimeout[0] > 0 {
			effectiveTimeout = customTimeout[0]
		}
	}
	if !noTimeout && effectiveTimeout == 0 && c.HTTPClient != nil && c.HTTPClient.Timeout > 0 {
		effectiveTimeout = c.HTTPClient.Timeout
	}

	ctx := context.Background()
	var cancel context.CancelFunc
	if effectiveTimeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, effectiveTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reqBody)
	if err != nil {
		return 0, nil, exitcode.NewInvalidArgs(fmt.Sprintf("Invalid request: %v", err))
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("Loopie-CLI/%s (Go)", config.Version))
	if c.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}

	client := c.HTTPClient
	if client == nil {
		client = &http.Client{}
	} else if noTimeout || (effectiveTimeout > 0 && client.Timeout != effectiveTimeout) {
		copied := *client
		copied.Timeout = 0 // rely on ctx deadline when overridden
		client = &copied
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, nil, exitcode.NewNetworkError(fmt.Sprintf("Request timed out connecting to Loopie server (%s). Please check network connection.", c.BaseURL))
		}
		if urlErr, ok := err.(*url.Error); ok && urlErr.Timeout() {
			return 0, nil, exitcode.NewNetworkError(fmt.Sprintf("Request timed out connecting to Loopie server (%s). Please check network connection.", c.BaseURL))
		}
		return 0, nil, exitcode.NewNetworkError(fmt.Sprintf("Unable to reach Loopie server (%s): %v. Please check network connection.", c.BaseURL, err))
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return resp.StatusCode, nil, exitcode.NewNetworkError(fmt.Sprintf("Failed to read server response: %v", err))
	}
	if len(respData) > maxResponseBytes {
		return resp.StatusCode, nil, exitcode.NewUpstreamError("Server response exceeded maximum allowed size (32MB)")
	}

	var jsonResp map[string]interface{}
	_ = json.Unmarshal(respData, &jsonResp)

	if resp.StatusCode >= 400 {
		msg := ""
		if jsonResp != nil {
			if m, ok := jsonResp["message"].(string); ok && m != "" {
				msg = m
			} else if e, ok := jsonResp["error"].(string); ok && e != "" {
				msg = e
			} else if d, ok := jsonResp["detail"]; ok {
				if ds, ok := d.(string); ok {
					msg = ds
				} else {
					b, _ := json.Marshal(d)
					msg = string(b)
				}
			}
		}

		rawStr := string(respData)
		isHTML := strings.Contains(strings.ToLower(rawStr), "<html") || strings.Contains(strings.ToLower(rawStr), "<!doctype")

		if msg == "" {
			if isHTML {
				msg = fmt.Sprintf("Server returned HTTP %d", resp.StatusCode)
			} else {
				msg = rawStr
			}
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}

		// If server returned an HTML error page (e.g. Nginx 404/502/504), fail fast as gateway/network error
		if isHTML {
			if resp.StatusCode == 404 {
				return resp.StatusCode, nil, exitcode.New("upstream", "NETWORK_ERROR", fmt.Sprintf("API endpoint not found (HTTP 404) at %s%s. Please verify API server status.", c.BaseURL, path), exitcode.ExitUpstreamError)
			}
			if resp.StatusCode >= 500 {
				return resp.StatusCode, nil, exitcode.New("upstream", "NETWORK_ERROR", fmt.Sprintf("Server gateway error (HTTP %d) at %s%s. Please check server status.", resp.StatusCode, c.BaseURL, path), exitcode.ExitUpstreamError)
			}
		}

		// Detect characteristic backend ClickHouse exceptions and translate them into structured diagnostics.
		if strings.Contains(msg, "DB::Exception") || strings.Contains(msg, "Code: ") {
			diag := sqlguard.ClassifyClickHouseError(msg)
			if diag.Category != sqlguard.CatGeneralSQLError {
				return resp.StatusCode, nil, diag.ToAppError()
			}
		}

		switch resp.StatusCode {
		case 401:
			if c.CredentialSource == "account_device_token" && c.AccountEmail != "" {
				status := c.DeviceStatus
				if status == "" {
					if entry, _ := account.GetCurrentEntry(); entry != nil && strings.EqualFold(entry.Email, c.AccountEmail) {
						status = entry.DeviceTokenStatus
					}
				}
				if status == account.DeviceStatusPendingActivation || status == "pending" {
					e := exitcode.NewAuthRequired("Email activation link has not been clicked or activated yet. Click the link in your inbox and retry, or run `loopie auth login` for browser sign-in.")
					e.Remedy = "Click the activation link in your email and retry, or run `loopie auth login` for browser sign-in."
					e.SuggestedCommand = "loopie auth login"
					e.NextAction = "APPROVE_MAGIC_LINK_OR_BROWSER_LOGIN"
					return resp.StatusCode, nil, e
				}
				if status == account.DeviceStatusApproved {
					_ = account.SetDeviceTokenStatus(c.AccountEmail, account.DeviceStatusExpired)
					c.DeviceStatus = account.DeviceStatusExpired
				}
			}
			return resp.StatusCode, nil, exitcode.NewAuthRequired(msg)
		case 403:
			e := exitcode.New("upstream", "PERMISSION_DENIED", msg, exitcode.ExitAuthRequired)
			e.Remedy = "Verify that the current Access Secret has permission to access this app."
			return resp.StatusCode, nil, e
		case 404:
			if strings.Contains(path, "/api-keys/") {
				e := exitcode.New("upstream", "KEY_NOT_FOUND", msg, exitcode.ExitInvalidArgs)
				e.Remedy = "Run `loopie auth secret list` to view valid key IDs."
				return resp.StatusCode, nil, e
			}
			if strings.Contains(path, "/apps/") && !strings.Contains(path, "/dashboards") && !strings.Contains(path, "/heatmap") && !strings.Contains(path, "/context") {
				e := exitcode.New("upstream", "APP_NOT_FOUND", msg, exitcode.ExitInvalidArgs)
				e.Remedy = "Verify the App ID and run `loopie apps list` to see available apps."
				return resp.StatusCode, nil, e
			}
			e := exitcode.New("upstream", "NOT_FOUND", msg, exitcode.ExitInvalidArgs)
			e.Remedy = "Requested resource was not found; check the target ID or server endpoint path."
			return resp.StatusCode, nil, e
		case 409:
			if strings.Contains(path, "/apps") {
				e := exitcode.New("upstream", "APP_EXISTS", msg, exitcode.ExitInvalidArgs)
				e.Remedy = "App already exists. Run `loopie apps list` to view existing apps."
				return resp.StatusCode, nil, e
			}
			return resp.StatusCode, nil, exitcode.New("upstream", "CONFLICT", msg, exitcode.ExitInvalidArgs)
		case 429:
			return resp.StatusCode, nil, exitcode.NewRateLimited(msg)
		case 400, 422:
			return resp.StatusCode, nil, exitcode.NewInvalidArgs(msg)
		default:
			if resp.StatusCode >= 500 {
				return resp.StatusCode, nil, exitcode.NewUpstreamError(msg)
			}
			e := exitcode.New("upstream", fmt.Sprintf("HTTP_%d", resp.StatusCode), msg, exitcode.ExitUpstreamError)
			e.Remedy = "Server returned an unexpected status code. Try again later or contact Loopie support."
			return resp.StatusCode, nil, e
		}
	}

	// Optimistic auto-promotion: when using a pending_activation device_token and a non-probe endpoint returns 2xx,
	// verify authenticated == true via /api/me before promoting to approved.
	if c.CredentialSource == "account_device_token" && c.AccountEmail != "" && c.Secret != "" &&
		(c.DeviceStatus == account.DeviceStatusPendingActivation || c.DeviceStatus == "pending") &&
		isOptimisticPromoEligiblePath(path) &&
		c.verifyDeviceTokenAuthenticated() {
		_ = account.SetDeviceTokenStatus(c.AccountEmail, account.DeviceStatusApproved)
		c.DeviceStatus = account.DeviceStatusApproved
	}

	return resp.StatusCode, respData, nil
}

// requestJSON executes an HTTP request and parses the JSON response, treating HTTP 204 No Content
// and empty 2xx DELETE responses as {"ok": true}.
func (c *APIClient) requestJSON(method, path string, body interface{}, customTimeout ...time.Duration) (map[string]interface{}, error) {
	statusCode, bytesResp, err := c.requestWithStatus(method, path, body, customTimeout...)
	if err != nil {
		return nil, err
	}
	if (statusCode == http.StatusNoContent || method == http.MethodDelete) && len(bytes.TrimSpace(bytesResp)) == 0 {
		return map[string]interface{}{"ok": true}, nil
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) parseJSON(data []byte) (map[string]interface{}, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, exitcode.NewUpstreamError("Server returned an empty response body where JSON was expected")
	}

	var result map[string]interface{}
	if err := json.Unmarshal(trimmed, &result); err == nil {
		if result == nil {
			return nil, exitcode.NewUpstreamError("Server returned JSON null where a JSON object or array was expected")
		}
		if _, hasOK := result["ok"]; !hasOK {
			result["ok"] = true
		}
		return result, nil
	}

	var list []interface{}
	if errList := json.Unmarshal(trimmed, &list); errList == nil && list != nil {
		return map[string]interface{}{"ok": true, "data": list}, nil
	}

	preview := string(trimmed)
	if len(preview) > 120 {
		preview = preview[:120] + "..."
	}
	return nil, exitcode.NewUpstreamError(fmt.Sprintf("Server returned non-JSON response: %q", preview))
}

func (c *APIClient) Connect(data interface{}, customTimeout ...time.Duration) (map[string]interface{}, error) {
	t := 8 * time.Second
	if len(customTimeout) > 0 {
		t = customTimeout[0]
	}
	return c.requestJSON("POST", "/api/connect", data, t)
}

func (c *APIClient) StartEmail(data interface{}) (map[string]interface{}, error) {
	return c.requestJSON("POST", "/api/auth/email/start", data)
}

func (c *APIClient) StartEmailWithRetry(data interface{}, retries int, baseMs int) (map[string]interface{}, error) {
	var lastErr error
	for i := 0; i <= retries; i++ {
		res, err := c.StartEmail(data)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if appErr, ok := err.(*exitcode.AppError); ok {
			if appErr.ExitCode == exitcode.ExitInvalidArgs || appErr.ExitCode == exitcode.ExitAuthRequired || appErr.ExitCode == exitcode.ExitNetworkError {
				return nil, err
			}
		}
		if i < retries {
			delay := time.Duration(float64(baseMs)*math.Pow(2, float64(i))) * time.Millisecond
			time.Sleep(delay)
		}
	}
	return nil, lastErr
}

func (c *APIClient) CheckEmailStatus(token string) (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/auth/email-status?token="+url.QueryEscape(token), nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) ListAccessSecrets() (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/auth/api-keys", nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) CreateAccessSecret(data interface{}) (map[string]interface{}, error) {
	return c.requestJSON("POST", "/api/auth/api-keys", data)
}

func (c *APIClient) RevokeAccessSecret(apiKeyId string) (map[string]interface{}, error) {
	res, err := c.requestJSON("DELETE", "/api/auth/api-keys/"+url.PathEscape(apiKeyId), nil)
	if err != nil {
		return nil, err
	}
	if _, has := res["key_id"]; !has {
		res["key_id"] = apiKeyId
	}
	if _, has := res["revoked"]; !has {
		res["revoked"] = true
	}
	return res, nil
}

func (c *APIClient) Me(customTimeout ...time.Duration) (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/me", nil, customTimeout...)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) Whoami() (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/ai/whoami", nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) ListApps() (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/apps", nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) BindApp(appId, appName string) (map[string]interface{}, error) {
	payload := map[string]string{
		"app_id":       appId,
		"app_name":     appName,
		"project_name": appName,
	}
	res, err := c.requestJSON("POST", "/api/apps/bind", payload)
	if err != nil {
		// Fallback to /api/projects/bind for legacy server compatibility.
		var appErr *exitcode.AppError
		if errors.As(err, &appErr) && (appErr.Code == "NOT_FOUND" || appErr.Code == "APP_NOT_FOUND") {
			res, err = c.requestJSON("POST", "/api/projects/bind", payload)
		}
	}
	return res, err
}

func (c *APIClient) UpdateTaxonomy(appId string, data interface{}) (map[string]interface{}, error) {
	return c.requestJSON("PUT", "/api/apps/"+url.PathEscape(appId)+"/taxonomy", data)
}

func (c *APIClient) DeleteApp(appId string) (map[string]interface{}, error) {
	res, err := c.requestJSON("DELETE", "/api/apps/"+url.PathEscape(appId), nil)
	if err != nil {
		return nil, err
	}
	if _, has := res["app_id"]; !has {
		res["app_id"] = appId
	}
	if _, has := res["deleted"]; !has {
		res["deleted"] = true
	}
	return res, nil
}

// buildFilterPayload maps strongly typed filter rules into backend request payloads, rejecting unknown operators.
func buildFilterPayload(filters []query.FilterRule) ([]map[string]interface{}, error) {
	filterPayload := make([]map[string]interface{}, 0, len(filters))
	for _, f := range filters {
		val := f.Value
		var op string
		switch f.Operator {
		case query.OpEquals:
			if strVal, ok := val.(string); ok && strings.Contains(strVal, ",") {
				// Convert comma-separated strings into an `in` slice only for OpEquals.
				op = "in"
				parts := strings.Split(strVal, ",")
				list := make([]string, 0, len(parts))
				for _, p := range parts {
					if item := strings.TrimSpace(p); item != "" {
						list = append(list, item)
					}
				}
				val = list
			} else {
				op = "eq"
			}
		case query.OpNotEquals:
			op = "neq"
		case query.OpGreaterThan:
			op = "gt"
		case query.OpGreaterThanOrEq:
			op = "gte"
		case query.OpLessThan:
			op = "lt"
		case query.OpLessThanOrEq:
			op = "lte"
		case query.OpIn:
			op = "in"
		case query.OpNotIn:
			op = "not_in"
		case query.OpContains:
			op = "contains"
		default:
			return nil, exitcode.NewInvalidArgs(fmt.Sprintf("Unsupported filter operator %q for field %q", f.Operator, f.Field))
		}

		if f.Field != "" && val != nil {
			filterPayload = append(filterPayload, map[string]interface{}{
				"field": f.Field,
				"op":    op,
				"value": val,
			})
		}
	}
	return filterPayload, nil
}

// QueryAnalyticsTyped executes a strongly typed multi-dimensional time-series query.
func (c *APIClient) QueryAnalyticsTyped(appId string, req *query.QueryDefinition) (*query.AnalyticsResponse, error) {
	if req == nil {
		return nil, exitcode.NewInvalidArgs("Query definition cannot be nil.")
	}
	rangeStr := "7d"
	if req.DateRange != nil && req.DateRange.Raw != "" {
		rangeStr = req.DateRange.Raw
	}

	// 1. Validate and map backend time grain (never silently downgrade unsupported grains to none).
	rawGrain := strings.TrimSpace(string(req.TimeGrain))
	backendGrain := "none"
	switch strings.ToLower(rawGrain) {
	case "", "none":
		backendGrain = "none"
	case "day", "1d", "d", "daily":
		backendGrain = "day"
	case "hour", "1h", "h", "hourly":
		backendGrain = "hour"
	default:
		return nil, exitcode.NewInvalidArgs(
			fmt.Sprintf("Unsupported time grain %q for analytics query. Backend supports: none, hour (1h), day (1d).", rawGrain),
		)
	}

	// 2. Validate and map all filters before issuing the HTTP request.
	filterPayload, err := buildFilterPayload(req.Filters)
	if err != nil {
		return nil, err
	}

	// 3. Build backend AnalyticsQueryRequest payload.
	var panelsPayload []map[string]interface{}
	measures := req.Measures
	if len(measures) == 0 {
		measures = []string{"pageviews"}
	}

	for i, m := range measures {
		metricKey := strings.ToLower(strings.TrimSpace(m))
		backendMetric := metricKey
		title := strings.Title(strings.ReplaceAll(backendMetric, "_", " "))
		switch metricKey {
		case "pv", "pageview", "pageviews":
			backendMetric = "pageviews"
			title = "Pageviews (PV)"
		case "uv", "unique_visitor", "unique_visitors", "visitor", "visitors":
			backendMetric = "unique_visitors"
			title = "Unique Visitors (UV)"
		case "session", "sessions":
			backendMetric = "sessions"
			title = "Sessions"
		case "event", "events", "event_count":
			backendMetric = "event_count"
			title = "Event Count"
		case "click", "clicks":
			backendMetric = "clicks"
			title = "Clicks"
		case "scroll", "scrolls":
			backendMetric = "scrolls"
			title = "Scrolls"
		case "custom_event", "custom_events":
			backendMetric = "custom_events"
			title = "Custom Events"
		case "bounce_rate":
			backendMetric = "bounce_rate"
			title = "Bounce Rate"
		case "duration", "avg_duration", "average_session_duration_seconds":
			backendMetric = "average_session_duration_seconds"
			title = "Average Duration (s)"
		case "conversion_funnel", "funnel":
			backendMetric = "conversion_funnel"
			title = "Conversion Funnel"
		case "retention", "daily_retention":
			backendMetric = "daily_retention"
			title = "Daily Retention"
		}

		chartType := req.ChartType
		if chartType == "" {
			if backendGrain != "none" {
				chartType = "line"
			} else {
				chartType = "bar"
			}
		}

		pQuery := map[string]interface{}{
			"panel_id":   fmt.Sprintf("panel_%s_%d", backendMetric, i+1),
			"title":      title,
			"metric":     backendMetric,
			"chart_type": chartType,
			"time_grain": backendGrain,
			"zero_fill":  req.ZeroFill,
			"limit":      req.Limit,
			"filters":    filterPayload,
		}
		if len(req.Dimensions) > 0 && req.Dimensions[0] != "" {
			pQuery["dimension"] = req.Dimensions[0]
		}
		panelsPayload = append(panelsPayload, pQuery)
	}

	loc, resolvedTZ, _ := query.ResolveLocation(req.Timezone)
	ianaTZ := query.ResolveIANATimezone(resolvedTZ, loc)

	backendReq := map[string]interface{}{
		"env":       req.Env,
		"range":     rangeStr,
		"timezone":  ianaTZ,
		"tz":        ianaTZ,
		"zero_fill": req.ZeroFill,
		"panels":    panelsPayload,
	}
	if req.DateRange != nil && !req.DateRange.StartTime.IsZero() && !req.DateRange.EndTime.IsZero() {
		startUTC, endUTC := req.DateRange.EffectiveUTCWindow(time.Now())
		backendReq["start_time"] = startUTC.Format(time.RFC3339)
		backendReq["end_time"] = endUTC.Format(time.RFC3339)
		if !req.DateRange.IsRelative {
			backendReq["from"] = startUTC.Format(time.RFC3339)
			backendReq["to"] = endUTC.Format(time.RFC3339)
		}
	}

	bytesResp, err := c.Request("POST", "/api/ai/apps/"+url.PathEscape(appId)+"/analytics/query", backendReq)
	if err != nil {
		return nil, err
	}
	var rawMap map[string]interface{}
	if err := json.Unmarshal(bytesResp, &rawMap); err != nil || rawMap == nil {
		return nil, exitcode.NewUpstreamError(fmt.Sprintf("Failed to parse query response: %v", err))
	}

	resp := &query.AnalyticsResponse{
		ResultMetadata: query.ReadResultMetadata(rawMap),
		OK:             true,
		AppID:          appId,
		Env:            req.Env,
		Range:          rangeStr,
		Timezone:       ianaTZ,
	}

	if env, ok := rawMap["env"].(string); ok && env != "" {
		resp.Env = env
	}
	if returnedRange, ok := rawMap["range"].(string); ok && returnedRange != "" {
		resp.Range = returnedRange
	}
	if timezone, ok := rawMap["timezone"].(string); ok && timezone != "" {
		resp.Timezone = timezone
	}

	hasGroupBy := len(req.Dimensions) > 0 && req.Dimensions[0] != ""
	isTimeSeries := !hasGroupBy && backendGrain != "none"

	// Parse response panels.
	if rawPanels, ok := rawMap["panels"].([]interface{}); ok {
		for i, rp := range rawPanels {
			pm, ok := rp.(map[string]interface{})
			if !ok {
				continue
			}
			panelID := fmt.Sprintf("%v", pm["panel_id"])
			title := fmt.Sprintf("%v", pm["title"])
			metric := fmt.Sprintf("%v", pm["metric"])
			if metric == "<nil>" || metric == "" {
				metric = fmt.Sprintf("metric_%d", i+1)
			}
			grain := fmt.Sprintf("%v", pm["time_grain"])

			var points []query.TimeSeriesPoint
			// Accept either `rows` or `data`.
			rowList, ok := pm["rows"].([]interface{})
			if !ok || len(rowList) == 0 {
				rowList, _ = pm["data"].([]interface{})
			}

			for _, d := range rowList {
				if dm, ok := d.(map[string]interface{}); ok {
					ts := ""
					if b, exists := dm["bucket"]; exists && b != nil {
						ts = fmt.Sprintf("%v", b)
					}
					if ts == "" || ts == "<nil>" {
						if dim, exists := dm["dimension"]; exists && dim != nil {
							ts = fmt.Sprintf("%v", dim)
						}
					}
					if ts == "" || ts == "<nil>" {
						if t, exists := dm["timestamp"]; exists && t != nil {
							ts = fmt.Sprintf("%v", t)
						} else if dt, exists := dm["date"]; exists && dt != nil {
							ts = fmt.Sprintf("%v", dt)
						}
					}
					if ts == "" || ts == "<nil>" {
						ts = "Total"
					}

					val := extractRowMetricValue(metric, dm)

					points = append(points, query.TimeSeriesPoint{
						Timestamp:  ts,
						Value:      val,
						Dimensions: dm,
					})
				}
			}

			// Apply zero-fill only for non-"all" day-grain series without group-by or multi-currency/duplicate-timestamp rows.
			skipZeroFill := strings.EqualFold(strings.TrimSpace(metric), "revenue_composition") || hasMultiDimOrCurrencyRows(points)
			if req.ZeroFill && req.DateRange != nil && rangeStr != "all" && backendGrain == "day" && !hasGroupBy && !skipZeroFill {
				loc, _, _ := query.ResolveLocation(req.Timezone)
				points = query.ZeroFillTimeSeries(points, req.DateRange.StartTime, req.DateRange.EndTime, "1d", loc)
			}

			// Generate metric insights.
			insights := query.GenerateInsightsWithOptions(metric, points, rangeStr, req.Timezone, isTimeSeries)
			panelTotal := insights.Total
			panelNonAdditive := insights.TotalNonAdditive
			panelTotalNote := insights.TotalNote
			if panelNonAdditive && query.IsDeduplicatedCountMetric(metric) {
				// Use server-supplied whole-window deduplicated total if backend provides one; never sum buckets.
				for _, k := range []string{"deduplicated_total", "window_total", "total"} {
					if serverTotal, ok := extractNumberFromMap(pm, k); ok {
						panelTotal = serverTotal
						panelNonAdditive = false
						panelTotalNote = ""
						insights.Total = serverTotal
						insights.TotalNonAdditive = false
						insights.TotalNote = ""
						break
					}
				}
			}

			resp.Panels = append(resp.Panels, query.MetricPanelResult{
				ResultMetadata:   query.ReadResultMetadata(pm, rawMap),
				PanelID:          panelID,
				Title:            title,
				Metric:           metric,
				TimeGrain:        grain,
				Total:            panelTotal,
				TotalNonAdditive: panelNonAdditive,
				TotalNote:        panelTotalNote,
				Data:             points,
				CurrencySummary:  insights.CurrencySummary,
				Insights:         insights,
			})
		}
	}

	var briefLines []string
	for _, p := range resp.Panels {
		if p.Insights != nil && p.Insights.AgentBrief != "" {
			briefLines = append(briefLines, p.ValueHint+"\n"+p.Insights.AgentBrief)
		}
	}
	resp.AgentBrief = strings.Join(briefLines, "\n\n")

	return resp, nil
}

func extractNumberFromMap(dm map[string]interface{}, key string) (float64, bool) {
	raw, exists := dm[key]
	if !exists || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f, true
		}
	}
	return 0, false
}

func extractRowMetricValue(metric string, dm map[string]interface{}) float64 {
	m := strings.ToLower(strings.TrimSpace(metric))
	var keys []string
	switch m {
	case "revenue_composition":
		keys = []string{"revenue", "value", "count"}
	case "conversion_funnel":
		keys = []string{"users", "value", "count"}
	default:
		keys = []string{"value", "count", "revenue", "users"}
	}
	for _, k := range keys {
		if v, ok := extractNumberFromMap(dm, k); ok {
			return v
		}
	}
	return 0
}

func hasMultiDimOrCurrencyRows(points []query.TimeSeriesPoint) bool {
	seenTS := make(map[string]struct{}, len(points))
	for _, p := range points {
		if p.Dimensions != nil {
			if c, ok := p.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
				return true
			}
		}
		if _, dup := seenTS[p.Timestamp]; dup {
			return true
		}
		seenTS[p.Timestamp] = struct{}{}
	}
	return false
}

// ExecuteSQLAdvanced executes SQL with timeout control, safety settings, and parameter bindings.
func (c *APIClient) ExecuteSQLAdvanced(appId, queryStr string, settings, params map[string]string, customTimeout ...time.Duration) (map[string]interface{}, error) {
	start := time.Now()
	timeout := 30 * time.Second
	if len(customTimeout) > 0 {
		if customTimeout[0] < 0 {
			timeout = -1 // Explicitly disable timeout (--timeout 0 / --query-timeout 0).
		} else if customTimeout[0] > 0 {
			timeout = customTimeout[0]
		}
	}

	payload := map[string]interface{}{
		"sql": queryStr,
	}
	if len(settings) > 0 {
		payload["settings"] = settings
	}
	if len(params) > 0 {
		payload["params"] = params
	}

	bytesResp, err := c.Request("POST", "/api/mcp/apps/"+url.PathEscape(appId)+"/sql", payload, timeout)
	if err != nil {
		return nil, err
	}
	res, err := c.parseJSON(bytesResp)
	if err == nil && res != nil {
		if _, has := res["elapsed_ms"]; !has {
			res["elapsed_ms"] = time.Since(start).Milliseconds()
		}
	}
	return res, err
}

func applyRangeWindowQueryParams(qs url.Values, rangeVal, tz string, dr *query.DateRange) {
	if tz != "" {
		qs.Set("tz", tz)
		qs.Set("timezone", tz)
	}
	if dr == nil && rangeVal != "" {
		loc, _, err := query.ResolveLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		if parsed, pErr := query.ParseDateRange(rangeVal, loc); pErr == nil && parsed != nil && !parsed.IsRelative {
			dr = parsed
		}
	}
	if dr != nil && !dr.IsRelative && !dr.StartTime.IsZero() && !dr.EndTime.IsZero() {
		startUTC, endUTC := dr.EffectiveUTCWindow(time.Now())
		qs.Set("from", startUTC.Format(time.RFC3339))
		qs.Set("to", endUTC.Format(time.RFC3339))
	}
}

// SummaryTypedWithRange fetches the core traffic overview with optional explicit date bounds.
func (c *APIClient) SummaryTypedWithRange(appId, rangeVal, env, tz string, dr *query.DateRange) (*query.TrafficSummary, error) {
	if rangeVal == "" {
		rangeVal = "7d"
	}
	if env == "" {
		env = "production"
	}
	qs := url.Values{"range": {rangeVal}, "env": {env}}
	applyRangeWindowQueryParams(qs, rangeVal, tz, dr)
	bytesResp, err := c.Request("GET", "/api/ai/apps/"+url.PathEscape(appId)+"/summary?"+qs.Encode(), nil)
	if err != nil {
		return nil, err
	}

	var rawMap map[string]interface{}
	if err := json.Unmarshal(bytesResp, &rawMap); err != nil || rawMap == nil {
		return nil, exitcode.NewUpstreamError(fmt.Sprintf("Failed to parse summary response: %v", err))
	}

	dataMap := rawMap
	if d, ok := rawMap["data"].(map[string]interface{}); ok {
		dataMap = d
	}
	sumMap, _ := dataMap["summary"].(map[string]interface{})
	audMap, _ := dataMap["audience"].(map[string]interface{})
	if sumMap == nil {
		sumMap, _ = rawMap["summary"].(map[string]interface{})
	}
	if audMap == nil {
		audMap, _ = rawMap["audience"].(map[string]interface{})
	}

	parseNum := func(keys ...string) int64 {
		for _, k := range keys {
			if sumMap != nil {
				if v, ok := sumMap[k]; ok && v != nil {
					if f, ok := v.(float64); ok {
						return int64(f)
					}
				}
			}
			if audMap != nil {
				if v, ok := audMap[k]; ok && v != nil {
					if f, ok := v.(float64); ok {
						return int64(f)
					}
				}
			}
			if v, ok := dataMap[k]; ok && v != nil {
				if f, ok := v.(float64); ok {
					return int64(f)
				}
			}
		}
		return 0
	}
	parseFloatWithPresent := func(keys ...string) (float64, bool) {
		for _, k := range keys {
			if audMap != nil {
				if v, ok := audMap[k]; ok && v != nil {
					if f, ok := v.(float64); ok {
						return f, true
					}
				}
			}
			if sumMap != nil {
				if v, ok := sumMap[k]; ok && v != nil {
					if f, ok := v.(float64); ok {
						return f, true
					}
				}
			}
			if v, ok := dataMap[k]; ok && v != nil {
				if f, ok := v.(float64); ok {
					return f, true
				}
			}
		}
		return 0.0, false
	}
	parseFloat := func(keys ...string) float64 {
		v, _ := parseFloatWithPresent(keys...)
		return v
	}

	// Prefer explicit bounce_rate_pct (already 0-100); only scale ratio bounce_rate in (0, 1.0] to percentage.
	bounceRate, hasPct := parseFloatWithPresent("bounce_rate_pct")
	if !hasPct {
		if br, hasRatio := parseFloatWithPresent("bounce_rate"); hasRatio {
			if br > 0 && br <= 1.0 {
				bounceRate = br * 100.0
			} else {
				bounceRate = br
			}
		}
	}

	uv, uvSource := query.ReadVisitorCount(sumMap, audMap, dataMap, rawMap)
	uvNumber, _ := uv.(float64)
	summary := &query.TrafficSummary{
		ResultMetadata: query.ReadResultMetadata(sumMap, dataMap, rawMap),
		UVSource:       uvSource,
		OK:             true,
		AppID:          appId,
		Range:          rangeVal,
		Env:            env,
		Timezone:       tz,
		PV:             parseNum("pageview_count", "pv", "pageviews", "total_pv"),
		UV:             int64(uvNumber),
		AvgDurationSec: parseFloat("average_session_duration_seconds", "avg_duration", "avg_duration_s", "duration"),
		BounceRatePct:  bounceRate,
	}

	summary.AgentBrief = fmt.Sprintf("• Traffic Overview [%s, Env:%s, TZ:%s]: PV=%d, UV=%d, AvgDuration=%.1fs, BounceRate=%.1f%%",
		rangeVal, env, tz, summary.PV, summary.UV, summary.AvgDurationSec, summary.BounceRatePct)
	summary.AgentBrief += "\n" + summary.ValueHint
	if uvSource != "unique_visitors" && uvSource != "uv" {
		summary.AgentBrief += "\n" + query.VisitorSourceHint(uvSource)
	}

	return summary, nil
}

func (c *APIClient) Summary(appId, rangeVal, env string) (map[string]interface{}, error) {
	if rangeVal == "" {
		rangeVal = "7d"
	}
	if env == "" {
		env = "production"
	}
	qs := url.Values{"range": {rangeVal}, "env": {env}}.Encode()
	bytesResp, err := c.Request("GET", "/api/ai/apps/"+url.PathEscape(appId)+"/summary?"+qs, nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) Pages(appId, rangeVal, env string, limit int) (map[string]interface{}, error) {
	return c.PagesWithWindow(appId, rangeVal, env, "", limit, nil)
}

func (c *APIClient) PagesWithWindow(appId, rangeVal, env, tz string, limit int, dr *query.DateRange) (map[string]interface{}, error) {
	if rangeVal == "" {
		rangeVal = "7d"
	}
	if env == "" {
		env = "production"
	}
	if limit <= 0 {
		limit = 10
	}
	qs := url.Values{"range": {rangeVal}, "env": {env}, "limit": {fmt.Sprintf("%d", limit)}}
	applyRangeWindowQueryParams(qs, rangeVal, tz, dr)
	bytesResp, err := c.Request("GET", "/api/ai/apps/"+url.PathEscape(appId)+"/pages?"+qs.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) Paths(appId, rangeVal, env string) (map[string]interface{}, error) {
	return c.PathsWithWindow(appId, rangeVal, env, "", nil)
}

func (c *APIClient) PathsWithWindow(appId, rangeVal, env, tz string, dr *query.DateRange) (map[string]interface{}, error) {
	if rangeVal == "" {
		rangeVal = "7d"
	}
	if env == "" {
		env = "production"
	}
	qs := url.Values{"range": {rangeVal}, "env": {env}}
	applyRangeWindowQueryParams(qs, rangeVal, tz, dr)
	bytesResp, err := c.Request("GET", "/api/ai/apps/"+url.PathEscape(appId)+"/paths?"+qs.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) Heatmap(appId, templateId, env, domHash string) (map[string]interface{}, error) {
	if env == "" {
		env = "production"
	}
	vals := url.Values{}
	vals.Set("template_id", templateId)
	vals.Set("env", env)
	if domHash != "" {
		vals.Set("dom_hash", domHash)
	}
	bytesResp, err := c.Request("GET", "/api/mcp/apps/"+url.PathEscape(appId)+"/heatmap?"+vals.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.parseJSON(bytesResp)
	if err == nil && res != nil {
		if _, has := res["template_id"]; !has {
			res["template_id"] = templateId
		}
	}
	return res, err
}

func (c *APIClient) GetProjectContext(appId string) (map[string]interface{}, error) {
	bytesResp, err := c.Request("GET", "/api/apps/"+url.PathEscape(appId)+"/context", nil, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return c.parseJSON(bytesResp)
}

func (c *APIClient) UploadProjectContext(appId string, data interface{}) (map[string]interface{}, error) {
	return c.requestJSON("PUT", "/api/apps/"+url.PathEscape(appId)+"/context", data, 5*time.Second)
}

func (c *APIClient) DeleteProjectContext(appId string) (map[string]interface{}, error) {
	return c.requestJSON("DELETE", "/api/apps/"+url.PathEscape(appId)+"/context", nil, 5*time.Second)
}

func (c *APIClient) TestConnectivity() (int64, error) {
	start := time.Now()
	timeout := 5 * time.Second
	if c.HTTPClient != nil && c.HTTPClient.Timeout > 0 && c.HTTPClient.Timeout < timeout {
		timeout = c.HTTPClient.Timeout
	}
	// Probe /api/health and /api/connect using a credential-free copy so Bearer tokens are never leaked and local account state is untouched.
	probe := *c
	probe.Secret = ""
	probe.CredentialSource = ""
	probe.AccountEmail = ""
	probe.DeviceStatus = ""

	_, err := probe.Request("GET", "/api/health", nil, timeout)
	if err != nil {
		_, err2 := probe.Request("POST", "/api/connect", map[string]string{"ping": "1"}, timeout)
		if err2 != nil {
			return 0, err // Return the first error to preserve the original failure reason.
		}
	}
	return time.Since(start).Milliseconds(), nil
}

// GetAppMetadata prefers GET /api/mcp/apps/{app_id}/metadata and falls back to /api/ai/apps/{app_id}/analytics/schema if MCP scope is unavailable.
func (c *APIClient) GetAppMetadata(appId string) (map[string]interface{}, error) {
	escaped := url.PathEscape(appId)
	bytesResp, err := c.Request("GET", "/api/mcp/apps/"+escaped+"/metadata", nil)
	if err != nil {
		var appErr *exitcode.AppError
		if errors.As(err, &appErr) && (appErr.ExitCode == exitcode.ExitAuthRequired || appErr.Code == "NOT_FOUND" || appErr.Code == "APP_NOT_FOUND") {
			if fbBytes, fbErr := c.Request("GET", "/api/ai/apps/"+escaped+"/analytics/schema", nil); fbErr == nil {
				return c.parseJSON(fbBytes)
			}
		}
		return nil, err
	}
	return c.parseJSON(bytesResp)
}
