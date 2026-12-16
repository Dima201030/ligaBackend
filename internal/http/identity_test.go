package httpapi

import "testing"

func TestNormalizeIdentityProvider(t *testing.T) {
	got, ok := normalizeIdentityProvider("Firebase")
	if !ok || got != "firebase" {
		t.Fatalf("expected firebase, got %q ok=%v", got, ok)
	}
	for _, in := range []string{"firebase", "apple", "a1"} {
		got, ok := normalizeIdentityProvider(in)
		if !ok || got != in {
			t.Fatalf("expected ok for %q, got %q ok=%v", in, got, ok)
		}
	}
	for _, in := range []string{"", "1x", "has-dash", "abcdefghijklmnopqrstuvwxyz0123456789"} {
		if _, ok := normalizeIdentityProvider(in); ok {
			t.Fatalf("expected reject for %q", in)
		}
	}
}

func TestNormalizeProviderUID(t *testing.T) {
	got, ok := normalizeProviderUID("  abc123  ")
	if !ok || got != "abc123" {
		t.Fatalf("got %q ok=%v", got, ok)
	}
	if _, ok := normalizeProviderUID(""); ok {
		t.Fatal("empty should fail")
	}
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	if _, ok := normalizeProviderUID(string(long)); ok {
		t.Fatal("overlong should fail")
	}
}
