package netmon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookupInternet(t *testing.T) {
	reply := `{"ip":"203.0.113.7","org":"AS64500 Example Telecom","city":"Colombo","country":"LK"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, reply) }))
	defer srv.Close()
	got, err := LookupInternet(context.Background(), srv.Client(), srv.URL)
	if err != nil || got != (Internet{"203.0.113.7", "Example Telecom", "Colombo", "LK"}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{`<html>sign in to Wi-Fi</html>`, `{"ip":"not an ip"}`} {
		reply = bad
		if _, err := LookupInternet(context.Background(), srv.Client(), srv.URL); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
