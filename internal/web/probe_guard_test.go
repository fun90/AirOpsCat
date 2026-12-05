package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSensitiveProbeBan(t *testing.T) {
	now := time.Now()
	h := probeGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }), func() time.Time { return now }, nil)
	request := func(peer, forwarded, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = peer
		r.Header.Set("X-Forwarded-For", forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const proxy = "127.0.0.1:4567"
	const chain = "192.0.2.1, 203.0.113.2"
	for _, p := range []string{"/admin", "/healthz", "/.git/config", "/%2eenv.production"} {
		if code := request(proxy, chain, p); code != 204 {
			t.Fatal(p, code)
		}
	}
	for _, p := range []string{"/wp-login.php", "/admin"} {
		if code := request(proxy, chain, p); code != 403 {
			t.Fatal(p, code)
		}
	}
	if code := request("192.0.2.1:4321", chain, "/admin"); code != 204 {
		t.Fatal("转发头伪造导致误封", code)
	}
	now = now.Add(time.Hour)
	if code := request(proxy, chain, "/admin"); code != 204 {
		t.Fatal("未解封", code)
	}
}
