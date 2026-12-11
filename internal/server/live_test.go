package server_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sse reads events from a stream.
type sse struct {
	t  *testing.T
	rd *bufio.Reader
	ch chan [2]string
}

func openStream(t *testing.T, url string) *sse {
	t.Helper()
	res, err := http.Get(url)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("open %s: %v %v", url, res.StatusCode, err)
	}
	t.Cleanup(func() { res.Body.Close() })
	s := &sse{t: t, rd: bufio.NewReader(res.Body), ch: make(chan [2]string, 16)}
	go func() {
		var typ string
		for {
			line, err := s.rd.ReadString('\n')
			if err != nil {
				close(s.ch)
				return
			}
			line = strings.TrimRight(line, "\n")
			switch {
			case strings.HasPrefix(line, "event: "):
				typ = line[7:]
			case strings.HasPrefix(line, "data: "):
				s.ch <- [2]string{typ, line[6:]}
			}
		}
	}()
	return s
}

func (s *sse) next(want string) map[string]any {
	s.t.Helper()
	select {
	case ev := <-s.ch:
		if ev[0] != want {
			s.t.Fatalf("want event %s, got %s %s", want, ev[0], ev[1])
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(ev[1]), &out)
		return out
	case <-time.After(3 * time.Second):
		s.t.Fatalf("no %s event", want)
		return nil
	}
}

func post(t *testing.T, url, contentType string, body []byte) (int, map[string]any) {
	t.Helper()
	res, err := http.Post(url, contentType, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestAssetsAndRoom(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	code, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Live", "files": []map[string]string{{"path": "index.html", "content": "<p>hi</p>"}}})
	if code != 201 {
		t.Fatalf("create: %d", code)
	}
	id := str(a, "id")
	alice.do("PATCH", "/api/artifacts/"+id, map[string]any{"visibility": "public"})
	_, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	view := str(vt, "url")
	_, avt, _ := newClient(t, base).do("POST", "/api/artifacts/"+id+"/view-token", nil)
	anonView := str(avt, "url")

	t.Run("assets", func(t *testing.T) {
		png := []byte("\x89PNG\r\n\x1a\nfake")
		code, up := post(t, view+"_api/assets?name=dir/cat.png", "image/png", png)
		if code != 201 || str(up, "name") != "cat.png" || str(up, "content_type") != "image/png" {
			t.Fatalf("upload: %d %v", code, up)
		}
		res, err := http.Get(str(up, "url"))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !bytes.Equal(body, png) || res.Header.Get("Content-Type") != "image/png" ||
			!strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("serve: %d %q %q", res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Security-Policy"))
		}
		// Anyone who may view the artifact may fetch its files.
		if res, _ := http.Get(anonView + "_blob/" + str(up, "id")); res.StatusCode != 200 {
			t.Fatalf("anonymous fetch: %d", res.StatusCode)
		}
		if code, _ := post(t, view+"_api/assets?name=x.html", "text/html", []byte("<script>")); code != 415 {
			t.Fatalf("html upload: want 415, got %d", code)
		}
		if code, _ := post(t, anonView+"_api/assets?name=a.png", "image/png", png); code != 401 {
			t.Fatalf("anonymous upload: want 401, got %d", code)
		}
		if code, _ := post(t, view+"_api/assets?name=notes.md", "", []byte("# hi")); code != 201 {
			t.Fatalf("type from the extension: %d", code)
		}
		_, list, _ := alice.do("GET", view+"_api/assets", nil)
		if items, _ := list["assets"].([]any); len(items) != 2 {
			t.Fatalf("list: %v", list)
		}
		if code, _, _ := alice.do("DELETE", view+"_api/assets/"+str(up, "id"), nil); code != 204 {
			t.Fatalf("delete: %d", code)
		}
		if res, _ := http.Get(str(up, "url")); res.StatusCode != 404 {
			t.Fatalf("deleted file: want 404, got %d", res.StatusCode)
		}
	})

	t.Run("room", func(t *testing.T) {
		a := openStream(t, view+"_api/room")
		hello := a.next("hello")
		key := str(hello, "key")
		guest := openStream(t, anonView+"_api/room")
		gHello := guest.next("hello")
		if peer := a.next("peer"); str(peer, "user", "name") != "Guest" {
			t.Fatalf("guest join: %v", peer)
		}
		if code, _ := post(t, view+"_api/room/emit", "application/json", []byte(`{"key":"`+key+`","topic":"move","data":{"x":1}}`)); code != 204 {
			t.Fatalf("emit: %d", code)
		}
		if msg := guest.next("msg"); str(msg, "topic") != "move" || str(msg, "from", "user", "name") != "Alice" {
			t.Fatalf("msg: %v", msg)
		}
		gKey := str(gHello, "key")
		if code, _ := post(t, anonView+"_api/room/emit", "application/json", []byte(`{"key":"`+gKey+`","topic":"move","data":1}`)); code != 401 {
			t.Fatalf("guest emit: want 401, got %d", code)
		}
		if code, _ := post(t, anonView+"_api/room/presence", "application/json", []byte(`{"key":"`+gKey+`","state":{"cursor":[1,2]}}`)); code != 204 {
			t.Fatalf("guest presence: %d", code)
		}
		if peer := a.next("peer"); peer["state"] == nil {
			t.Fatalf("presence: %v", peer)
		}
		if code, _ := post(t, view+"_api/room/emit", "application/json", []byte(`{"key":"nope","topic":"t"}`)); code != 409 {
			t.Fatalf("unknown key: want 409, got %d", code)
		}
	})
}
