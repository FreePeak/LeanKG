package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// A relation question on the NL endpoint answers with the callers query gives:
// neither callees nor neighbours of neighbours.
func TestQueryGraphAnswersWhoCallsWithTheCallers(t *testing.T) {
	srv, _ := newServer(t)
	res, err := http.Post(srv.URL+"/api/query-graph", "application/json", bytes.NewBufferString(`{"question":"who calls login?"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Data struct {
			Nodes []struct {
				QN string `json:"qualified_name"`
			} `json:"nodes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range body.Data.Nodes {
		got = append(got, n.QN)
	}
	slices.Sort(got)
	if want := []string{"src/auth.rs::authenticate", "src/auth.rs::login"}; !slices.Equal(got, want) {
		t.Fatalf("nodes = %v, want %v (the seed and its one caller)", got, want)
	}
}
