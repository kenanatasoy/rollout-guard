// Package prometheus is a tiny client for the Prometheus instant-query API.
// It only does what the guard needs: run one query and return one number.
package prometheus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoData is returned when the query matched no series.
var ErrNoData = errors.New("query returned no data")

// Querier runs an instant query and returns a single value.
type Querier interface {
	Query(ctx context.Context, baseURL, query string) (float64, error)
}

// Client is an HTTP implementation of Querier.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a client with a sane default transport timeout.
func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type apiResponse struct {
	Status    string          `json:"status"`
	ErrorType string          `json:"errorType"`
	Error     string          `json:"error"`
	Data      json.RawMessage `json:"data"`
}

type queryData struct {
	ResultType string          `json:"resultType"`
	Result     json.RawMessage `json:"result"`
}

type vectorSample struct {
	Metric map[string]string `json:"metric"`
	Value  [2]any            `json:"value"`
}

// Query calls GET {baseURL}/api/v1/query and returns the single numeric result.
// A vector with more than one series is rejected: the guard must get one number.
func (c *Client) Query(ctx context.Context, baseURL, query string) (float64, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/v1/query")
	if err != nil {
		return 0, fmt.Errorf("bad prometheus url: %w", err)
	}
	q := u.Query()
	q.Set("query", query)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("prometheus request failed: %w", err)
	}
	defer resp.Body.Close()

	var body apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("decode prometheus response (HTTP %d): %w", resp.StatusCode, err)
	}
	if body.Status != "success" {
		return 0, fmt.Errorf("prometheus error (%s): %s", body.ErrorType, body.Error)
	}

	var data queryData
	if err := json.Unmarshal(body.Data, &data); err != nil {
		return 0, fmt.Errorf("decode query data: %w", err)
	}

	switch data.ResultType {
	case "scalar":
		var v [2]any
		if err := json.Unmarshal(data.Result, &v); err != nil {
			return 0, err
		}
		return parseValue(v)
	case "vector":
		var samples []vectorSample
		if err := json.Unmarshal(data.Result, &samples); err != nil {
			return 0, err
		}
		switch len(samples) {
		case 0:
			return 0, ErrNoData
		case 1:
			return parseValue(samples[0].Value)
		default:
			return 0, fmt.Errorf("query returned %d series, expected 1 (wrap it in sum() or max())", len(samples))
		}
	default:
		return 0, fmt.Errorf("unsupported result type %q", data.ResultType)
	}
}

func parseValue(v [2]any) (float64, error) {
	s, ok := v[1].(string)
	if !ok {
		return 0, fmt.Errorf("unexpected sample value %v", v[1])
	}
	return strconv.ParseFloat(s, 64)
}
