package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
)

// Many tabs race for one lease: exactly one gets it, the others learn only when it ends.
func TestDBAcquireRace(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Lock", "files": []map[string]string{{"path": "index.html", "content": "<p>lock</p>"}}})
	_, vt, _ := alice.do("POST", "/api/artifacts/"+str(a, "id")+"/view-token", nil)
	write := str(vt, "url") + "_api/db/write"

	const n = 24
	type reply struct {
		code int
		out  map[string]any
		err  error
	}
	replies := make([]reply, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			b, _ := json.Marshal(map[string]any{"ops": []map[string]any{{
				"op": "acquire", "path": "locks/editor", "holder": fmt.Sprintf("tab-%d", i), "ttl_ms": 60000,
				"data": map[string]any{"by": fmt.Sprintf("tab-%d", i)},
			}}})
			<-start
			res, err := http.Post(write, "application/json", bytes.NewReader(b))
			if err != nil {
				replies[i].err = err
				return
			}
			defer res.Body.Close()
			replies[i].code = res.StatusCode
			replies[i].err = json.NewDecoder(res.Body).Decode(&replies[i].out)
		})
	}
	close(start)
	wg.Wait()

	winner := ""
	for i, r := range replies {
		if r.err != nil || r.code != 200 {
			t.Fatalf("tab-%d: %d %v %v", i, r.code, r.out, r.err)
		}
		res, _ := r.out["results"].([]any)
		if len(res) != 1 {
			t.Fatalf("tab-%d: %v", i, r.out)
		}
		l := res[0].(map[string]any)
		if l["expires_at"] == nil {
			t.Fatalf("tab-%d: no expiry: %v", i, l)
		}
		if l["acquired"] == true {
			if winner != "" {
				t.Fatalf("two winners: %s and tab-%d", winner, i)
			}
			winner = fmt.Sprintf("tab-%d", i)
			if l["holder"] != winner || l["version"] != float64(1) {
				t.Fatalf("grant: %v", l)
			}
		} else if _, ok := l["holder"]; ok || l["acquired"] != false {
			t.Fatalf("busy must not reveal the holder: %v", l)
		}
	}
	if winner == "" {
		t.Fatal("nobody got the lease")
	}
	_, doc, _ := alice.do("GET", str(vt, "url")+"_api/db/doc?path=locks/editor", nil)
	if d, _ := doc["doc"].(map[string]any); d == nil || d["data"].(map[string]any)["by"] != winner || d["version"] != float64(1) {
		t.Fatalf("only the winner's data is merged: %v", doc)
	}
}
