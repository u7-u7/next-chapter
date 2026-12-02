package careerroadmap

import "testing"

func TestResourceURLValidMatchesExistingStorageSyntax(t *testing.T) {
	for _, address := range []string{"https://example.invalid/course", "https://example.invalid:8443/course?lang=zh#section"} {
		if !ResourceURLValid(address) {
			t.Fatal("valid stored HTTPS syntax rejected")
		}
	}
	for _, address := range []string{"http://example.invalid/course", "https://user:pass@example.invalid/", "https://example.invalid/?api_key=secret", "https://example.invalid/?%54OKEN=secret", "https://example.invalid/a\n", "https:///missing"} {
		if ResourceURLValid(address) {
			t.Fatal("unsafe stored resource URL accepted")
		}
	}
}
