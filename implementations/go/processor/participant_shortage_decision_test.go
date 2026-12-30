package processor

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestShortageDecisionSelectsOneResponse(t *testing.T) {
	t.Parallel()
	wait := shortageResponse{Wait: "20", Clock: "time.clock.main", Then: &shortageResponse{}}
	other := shortageResponse{Wait: "5", Clock: "time.clock.main", Then: &shortageResponse{}}
	definition := shortageDefinition{
		Single:    map[string]shortageResponse{"tokens": wait},
		Sets:      []shortageRule{{Blockers: []string{"images", "tokens"}, Response: wait}},
		Otherwise: &other,
	}
	bare := shortageDefinition{Single: definition.Single, Sets: definition.Sets}
	for name, test := range map[string]struct {
		definition shortageDefinition
		blockers   []string
		want       shortageResponse
	}{
		"listed blocker":         {definition, []string{"tokens"}, wait},
		"unlisted blocker":       {definition, []string{"images"}, shortageResponse{}},
		"exact set":              {definition, []string{"images", "tokens"}, wait},
		"permuted set":           {definition, []string{"tokens", "images"}, wait},
		"subset never wins":      {definition, []string{"images", "tokens", "uploads"}, other},
		"fallback":               {definition, []string{"tokens", "uploads"}, other},
		"refusal without a rule": {bare, []string{"tokens", "uploads"}, shortageResponse{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(test.want, test.definition.respond(test.blockers)); diff != "" {
				t.Fatalf("response (-want +got): %s", diff)
			}
		})
	}
}

func TestShortageDecisionKeepsTheAuthorForm(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`"refuse"`, `{"wait":20,"clock":"c","then":"refuse"}`, `{"wait":20,"clock":"c","then":{"truncate":"budget","assertion_ref":"a"}}`} {
		var response shortageResponse
		if err := json.Unmarshal([]byte(raw), &response); err != nil {
			t.Fatal(err)
		}
		if got, err := json.Marshal(response); err != nil || string(got) != raw {
			t.Errorf("got %s want %s err=%v", got, raw, err)
		}
	}
}
