package migrate

import (
	"encoding/json"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// Decision is the part of a decision record the migration reads. The client
// keeps Document.record as raw JSON, so it is decoded here, once.
type Decision struct {
	Key                  string `json:"key"`
	Status               string `json:"status"`
	DecidedAt            string `json:"decidedAt"`
	ContextMarkdown      string `json:"contextMarkdown"`
	DecisionMarkdown     string `json:"decisionMarkdown"`
	ConsequencesMarkdown string `json:"consequencesMarkdown"`
	Supersedes           *struct {
		Id  string `json:"id"`
		Key string `json:"key"`
	} `json:"supersedes"`
}

// DecisionOf decodes a document's decision record; the zero value when it
// has none.
func DecisionOf(d *orbitclient.Document) Decision {
	var r Decision
	if d != nil && len(d.Record) > 0 {
		_ = json.Unmarshal(d.Record, &r)
	}
	return r
}
