package archify

import (
	"errors"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/jsonextract"
)

// Reading the document out of a model's answer (ARCHIFY-007).

// ErrNoDocument is an answer with no JSON object in it.
var ErrNoDocument = errors.New("the AI answered no diagram")

// extractDocument finds the JSON object in a model's answer: the whole answer when it is one, else
// the first balanced `{…}` that parses — a model asked for JSON alone still writes a sentence before
// it now and then, or wraps it in a fence.
func extractDocument(answer string) ([]byte, error) {
	if document, found := jsonextract.FirstObject(answer); found {
		return document, nil
	}
	return nil, ErrNoDocument
}
