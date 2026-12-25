package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTroubleEndpointGates(t *testing.T) {
	app := testPanel(t)
	pw := b64Token()
	if err := app.acc.setup(M{"username": "test", "password": pw, "password_confirm": pw}); err != nil {
		t.Fatal(err)
	}
	sid, s := app.createSession("test")
	for _, action := range []string{"traffic-path", "coexistence"} {
		for _, tc := range []struct {
			login, csrf, busy bool
			status            int
		}{
			{false, false, false, 401}, {true, false, false, 403}, {true, true, true, 429}, {true, true, false, 400},
		} {
			req := httptest.NewRequest("POST", "http://127.0.0.1:18092/api/"+action, strings.NewReader(`{"unexpected":"must-not-echo"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://127.0.0.1:18092")
			req.RemoteAddr = "127.0.0.1:1234"
			if tc.login {
				req.AddCookie(&http.Cookie{Name: "ts_panel", Value: sid})
			}
			if tc.csrf {
				req.Header.Set("X-CSRF-Token", s.csrf)
			}
			if tc.busy {
				app.troubleSem <- struct{}{}
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			if tc.busy {
				<-app.troubleSem
			}
			if w.Code != tc.status || strings.Contains(w.Body.String(), "must-not-echo") || w.Header().Get("Cache-Control") != "no-store" || len(app.troubleSem) != 0 {
				t.Errorf("%s %v returned %d", action, tc, w.Code)
			}
		}
	}
}
func TestCoexistNegationScope(t *testing.T) {
	var s coexistScan
	s.filter("nat", "-A PREROUTING ! -s 192.0.2.0/24 -i opkgtun0 --dport 53 -j REDIRECT\n-A PREROUTING ! -i opkgtun0 ! --dport 53 -j REDIRECT", "opkgtun0")
	if s.hits["dns"] != 1 || s.hits["tunnel"] != 1 {
		t.Fatal(s.hits)
	}
}
