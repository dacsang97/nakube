package cluster

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
)

// SplitDocuments splits a multi-document YAML body on "---" separators.
// Documents that hold only whitespace or comments are skipped. Errors never
// include document text.
func SplitDocuments(body string) ([]string, error) {
	r := utilyaml.NewYAMLReader(bufio.NewReader(strings.NewReader(body)))
	var docs []string
	for {
		doc, err := r.Read()
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, errors.New("invalid YAML")
		}
		if blankDocument(string(doc)) {
			continue
		}
		docs = append(docs, string(doc))
	}
}

func blankDocument(doc string) bool {
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "---" || strings.HasPrefix(line, "#") {
			continue
		}
		return false
	}
	return true
}

// DryRunApplyAll previews every document with a server-side dry run, in
// order. It stops at the first failure; the error names the zero-based
// document index and never its text. Namespace defaulting matches
// DryRunApply. It does not write.
func (s *Session) DryRunApplyAll(ctx context.Context, body string) ([]ApplyPreview, error) {
	docs, err := SplitDocuments(body)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, errors.New("YAML has no documents")
	}
	out := make([]ApplyPreview, 0, len(docs))
	for i, doc := range docs {
		preview, err := s.DryRunApply(ctx, doc)
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", i, err)
		}
		out = append(out, *preview)
	}
	return out, nil
}

// ApplyAll writes every document in order. ids are the identities the
// confirm dialog captured, one per document; a count or identity mismatch
// is refused before anything is written. Partial failure: it stops at the
// first failed write and returns how many documents were applied, so a
// caller never reports the unapplied ones as done. Errors name the
// zero-based document index and never its text.
func (s *Session) ApplyAll(ctx context.Context, ids []Identity, body string) (int, error) {
	docs, err := SplitDocuments(body)
	if err != nil {
		return 0, err
	}
	if len(docs) != len(ids) {
		return 0, fmt.Errorf("YAML has %d documents but %d were confirmed", len(docs), len(ids))
	}
	prepared := make([]*applyDoc, len(docs))
	for i, doc := range docs {
		p, err := s.prepareApply(doc)
		if err != nil {
			return 0, fmt.Errorf("document %d: %w", i, err)
		}
		if err := identityMatches(ids[i], p.obj, p.gvk.Kind); err != nil {
			return 0, fmt.Errorf("document %d: %w", i, err)
		}
		prepared[i] = p
	}
	for i, p := range prepared {
		if err := s.patchApply(ctx, p); err != nil {
			return i, fmt.Errorf("document %d: %w", i, err)
		}
	}
	return len(prepared), nil
}
