package service_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/lafontaj/carddav-for-proton/service"
)

// A new password takes effect at the next request; the old one is then
// refused.
func TestPasswordChangesWithoutRestart(t *testing.T) {
	backend, err := service.NewBackend()
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	current := "old"
	h := service.HandlerWithPassword(backend, testUser, func() string {
		mu.Lock()
		defer mu.Unlock()
		return current
	}, nil)
	srv := httptest.NewServer(h)
	defer srv.Close()

	status := func(pass string) int {
		req, _ := http.NewRequest("PROPFIND", srv.URL+"/principal/", nil)
		req.SetBasicAuth(testUser, pass)
		req.Header.Set("Depth", "0")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if got := status("old"); got == http.StatusUnauthorized {
		t.Fatal("the password in force was refused")
	}
	mu.Lock()
	current = "new"
	mu.Unlock()
	if got := status("old"); got != http.StatusUnauthorized {
		t.Fatalf("old password: status %d", got)
	}
	if got := status("new"); got == http.StatusUnauthorized {
		t.Fatal("the new password was refused")
	}
}
