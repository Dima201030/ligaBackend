package httpapi

import (
	"net/http"
	"testing"
)

func TestOtlaFamilyHost(t *testing.T) {
	if !isOtlaFamilyHost("otla.space") || !isOtlaFamilyHost("admin.otla.space") || !isOtlaFamilyHost("www.otla.space") {
		t.Fatal("expected otla hosts")
	}
	if isOtlaFamilyHost("tournaments.pairly.space") || isOtlaFamilyHost("pairly.space") {
		t.Fatal("pairly hosts must stay on the legacy cookie")
	}
}

func TestRequestHostPrefersForwardedHost(t *testing.T) {
	r, err := http.NewRequest(http.MethodGet, "https://otla.space/", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = "127.0.0.1:3010"
	r.Header.Set("X-Forwarded-Host", "admin.otla.space")
	if got := requestHost(r); got != "admin.otla.space" {
		t.Fatalf("host=%q", got)
	}
}
