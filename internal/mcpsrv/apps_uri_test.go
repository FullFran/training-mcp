package mcpsrv

import (
	"context"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ChatGPT keeps a connection's tool list until the person refreshes it, so it
// keeps asking for the view URI it saw then. Every URI that was deployed must
// still answer, with the current view, under the URI that was asked for.
func TestEveryReleasedRestTimerURIServesTheCurrentView(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, liveClock))).Handler())
	ctx := context.Background()
	for _, uri := range []string{
		"ui://vibetraining/rest-timer/v1",
		"ui://vibetraining/rest-timer/v2",
		"ui://vibetraining/rest-timer/v4",
		"ui://vibetraining/rest-timer/v5",
	} {
		read, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			t.Errorf("%s: %v", uri, err)
			continue
		}
		if len(read.Contents) != 1 {
			t.Errorf("%s: contents = %d", uri, len(read.Contents))
			continue
		}
		c := read.Contents[0]
		if c.URI != uri || c.MIMEType != appMIMEType || c.Text != restTimerHTML {
			t.Errorf("%s: uri=%q mime=%q len=%d, want the current view (%d bytes)", uri, c.URI, c.MIMEType, len(c.Text), len(restTimerHTML))
		}
	}
	// Only the current one is advertised.
	list, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Resources) != 1 || list.Resources[0].URI != restTimerURI {
		t.Fatalf("resources = %+v", list.Resources)
	}
}
