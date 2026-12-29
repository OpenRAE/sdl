package processor

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
)

func participantText(input *string) string {
	if input == nil {
		return ""
	}
	return *input
}
func parseParticipantHistoryEvent(raw json.RawMessage) (behavior.Record, error) {
	var result behavior.Record
	owner, err := processorAdmissionOwner()
	if err != nil {
		return result, err
	}
	var fields map[string]json.RawMessage
	if participantDecode(raw, &fields) != nil {
		return result, participantContractInput()
	}
	fields["details"] = json.RawMessage(`{}`)
	if err := owner.CheckModelFragment("runtime-snapshot-v1", "#/$defs/ParticipantBehaviorHistoryEventModel", rawJSON(fields), participantRelationLimits()); err != nil {
		return result, participantContractInput()
	}
	if err := participantDecode(raw, &result); err != nil {
		return result, err
	}
	if result.Action == nil || !result.Valid() {
		return result, participantContractInput()
	}
	return result, nil
}
func participantHistoryMapping(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}
