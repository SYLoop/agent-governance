package retrieval

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/federation/subgraph"
)

// fakeRAG answers POST /query in the platform's shape (app/graph.py run_rag) and records the question.
func fakeRAG(t *testing.T, asked *string) *Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Question string }
		if r.Method != http.MethodPost || r.URL.Path != "/query" || json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		*asked = req.Question
		_, _ = w.Write([]byte(`{"question":"q","answer":"a","attempts":1,"eval_score":0.9,"eval_notes":"","retrieval_backend":"local-fallback",
			"documents":[{"id":3,"title":"t3","content":"c3","score":0.03,"dense_score":0.5,"fts_score":0.1},
			             {"id":1,"title":"t1","content":"c1","score":0.02,"dense_score":0.4,"fts_score":0.0}]}`))
	}))
	t.Cleanup(srv.Close)
	return &Resolver{RAG: subgraph.NewUpstream(srv.URL)}
}

func as(roles ...string) context.Context {
	return auth.WithClaims(context.Background(), auth.Claims{Subject: "u", TenantID: "t1", Roles: roles})
}

func TestSearchAndEndpointDocuments(t *testing.T) {
	var asked string
	r := fakeRAG(t, &asked)
	one := int64(1)
	res, err := (&queryResolver{r}).Search(as("viewer"), "argo rollback", &one)
	if err != nil || asked != "argo rollback" || res.Backend != "local-fallback" || res.Answer != "a" {
		t.Fatalf("search: %v %q %+v", err, asked, res)
	}
	if len(res.Documents) != 1 || *res.Documents[0] != (Document{ID: "3", Title: "t3", Content: "c3", Score: 0.03}) {
		t.Fatalf("documents: %+v", res.Documents)
	}
	docs, err := (&agentEndpointResolver{r}).Documents(as("auditor"), &AgentEndpoint{ID: "e1", Hostname: "build-01", Os: "linux"}, nil)
	if err != nil || asked != "build-01 linux" || len(docs) != 2 {
		t.Fatalf("endpoint documents: %v %q %d", err, asked, len(docs))
	}
}

func TestSearchRejectsAndFails(t *testing.T) {
	var asked string
	r := fakeRAG(t, &asked)
	if _, err := (&queryResolver{r}).Search(as("service"), "q", nil); err == nil || asked != "" {
		t.Fatalf("service role must be refused before the upstream call: %v %q", err, asked)
	}
	down := &Resolver{RAG: subgraph.NewUpstream("http://127.0.0.1:1")}
	if _, err := (&queryResolver{down}).Search(as("viewer"), "q", nil); err == nil {
		t.Fatal("upstream down must be an error")
	}
}
