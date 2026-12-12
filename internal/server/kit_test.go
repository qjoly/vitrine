package server_test

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The runtime imports the screenshot module from an opaque-origin page: it needs CORS and a JavaScript type.
func TestKitScreenshotModule(t *testing.T) {
	base := setup(t)
	get := func(path string) (*http.Response, string) {
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	_, runtime := get("/_kit/runtime.js")
	mod := regexp.MustCompile(`vendor/modern-screenshot-[0-9.]+\.mjs`).FindString(runtime)
	if mod == "" {
		t.Fatal("runtime.js does not import the screenshot module")
	}
	res, body := get("/_kit/" + mod)
	if res.StatusCode != 200 || !strings.Contains(body, "export {") {
		t.Fatalf("%s: %d", mod, res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("content type %q", ct)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("module served without CORS")
	}
	if res, _ := get("/_kit/vendor/LICENSE-modern-screenshot.txt"); res.StatusCode != 200 {
		t.Fatalf("license: %d", res.StatusCode)
	}
}
