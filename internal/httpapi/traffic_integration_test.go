package httpapi_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

func TestTrustsExactlyOneProxyHopForClientAddress(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PublicTrafficLimits = true }, func(baseURL string, _ *fixture) {
		send := func(forwardedFor string) (int, http.Header) {
			t.Helper()
			request, err := http.NewRequest(http.MethodGet, baseURL+"/api/search?q=hello&dir=folder", nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-Forwarded-For", forwardedFor)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.ReadAll(response.Body)
			_ = response.Body.Close()
			return response.StatusCode, response.Header
		}

		// The rightmost address is the one supplied by the single trusted proxy.
		// Different spoofed leftmost values must still share one client bucket.
		for index, spoofed := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"} {
			status, _ := send(spoofed + ", 198.51.100.20")
			if status != http.StatusOK {
				t.Fatalf("request %d status = %d", index, status)
			}
		}
		status, headers := send("10.0.0.99, 198.51.100.20")
		if status != http.StatusTooManyRequests ||
			headers.Get("Retry-After") != "60" ||
			headers.Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Fatalf("shared proxy client should be limited: %d headers=%v", status, headers)
		}
		status, _ = send("10.0.0.1, 198.51.100.21")
		if status != http.StatusOK {
			t.Fatalf("a different proxy-supplied address is a different client: %d", status)
		}
	})
}
