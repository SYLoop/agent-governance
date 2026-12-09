package retrieval

import (
	"context"
	"encoding/json"

	"github.com/SYProds/agent-governance/federation/subgraph"
)

// Resolver adapts the retrieval platform's query API. It owns no data.
type Resolver struct {
	RAG subgraph.Upstream
}

// queryResponse is POST /query on the wire (agentic-retrieval-platform app/graph.py run_rag).
type queryResponse struct {
	Answer    string `json:"answer"`
	Backend   string `json:"retrieval_backend"`
	Documents []struct {
		ID      json.Number `json:"id"`
		Title   string      `json:"title"`
		Content string      `json:"content"`
		Score   float64     `json:"score"`
	} `json:"documents"`
}

// ask runs one query for a caller with a product role and keeps the best limit documents.
func (r *Resolver) ask(ctx context.Context, question string, limit *int64) (*SearchResult, error) {
	if _, err := subgraph.Caller(ctx, subgraph.AnyRole); err != nil {
		return nil, err
	}
	n := 5
	if limit != nil && *limit > 0 && *limit < 50 {
		n = int(*limit)
	}
	var q queryResponse
	if err := r.RAG.Post(ctx, "/query", map[string]string{"question": question}, &q); err != nil {
		return nil, err
	}
	out := &SearchResult{Answer: q.Answer, Backend: q.Backend, Documents: []*Document{}}
	for _, d := range q.Documents {
		if len(out.Documents) == n {
			break
		}
		out.Documents = append(out.Documents, &Document{ID: d.ID.String(), Title: d.Title, Content: d.Content, Score: d.Score})
	}
	return out, nil
}
