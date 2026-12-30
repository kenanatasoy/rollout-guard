package prometheus

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func server(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("query") == "" {
			t.Error("query parameter missing")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestQuery(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    float64
		wantErr string
		noData  bool
	}{
		{
			name: "single vector sample",
			body: `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"0.042"]}]}}`,
			want: 0.042,
		},
		{
			name: "scalar",
			body: `{"status":"success","data":{"resultType":"scalar","result":[1700000000,"3"]}}`,
			want: 3,
		},
		{
			name:   "empty vector",
			body:   `{"status":"success","data":{"resultType":"vector","result":[]}}`,
			noData: true,
		},
		{
			name:    "several series",
			body:    `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"1"]},{"value":[1,"2"]}]}}`,
			wantErr: "expected 1",
		},
		{
			name:    "prometheus error",
			body:    `{"status":"error","errorType":"bad_data","error":"parse error"}`,
			wantErr: "parse error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := server(t, tt.body)
			got, err := NewClient().Query(context.Background(), srv.URL, "up")
			switch {
			case tt.noData:
				if !errors.Is(err, ErrNoData) {
					t.Fatalf("want ErrNoData, got %v", err)
				}
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if got != tt.want {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestQueryRespectsContextTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := NewClient().Query(ctx, srv.URL, "up"); err == nil {
		t.Fatal("expected a timeout error")
	}
	if time.Since(start) > time.Second {
		t.Fatal("query did not honour the context deadline")
	}
}
