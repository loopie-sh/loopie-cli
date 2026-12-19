package query

import (
	"encoding/json"
	"testing"
)

func TestSemanticEventFieldsSerializeAsQueryContract(t *testing.T) {
	req := QueryDefinition{
		AppID:      "app_test",
		Measures:   []string{MeasureControlActions, MeasureSuccessEvents, MeasureConversionRate},
		Dimensions: []string{DimensionEventID, DimensionEventType, DimensionBindingSource, DimensionAuthState},
		Filters:    []FilterRule{{Field: DimensionEventID, Operator: OpEquals, Value: "btn_signup_start"}},
		TimeGrain:  Grain1Day,
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded QueryDefinition
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Dimensions) != 4 || decoded.Filters[0].Field != DimensionEventID {
		t.Fatalf("semantic event fields were not preserved: %#v", decoded)
	}
}
