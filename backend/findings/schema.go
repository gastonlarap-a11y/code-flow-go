package findings

import _ "embed" // the schemas below are embedded at build time

// The two schemas, written to the strictest structured-output dialect in use (OpenAI's strict
// mode, which Codex shares): every property required, `null` instead of optional, no additional
// properties. A schema that passes there passes everywhere.
var (
	//go:embed schema/review.schema.json
	reviewSchema string
	//go:embed schema/ticket.schema.json
	ticketSchema string
)

// Schema is the JSON Schema an answer of this kind is held to.
func Schema(kind Kind) string {
	switch kind {
	case KindTicket:
		return ticketSchema
	case KindRereview:
		return rereviewSchema()
	default:
		return reviewSchema
	}
}
