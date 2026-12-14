package types

import (
	"encoding/json"
	"testing"
)

func TestSearchResultExposesContextHeaderForCitationLabels(t *testing.T) {
	result := SearchResult{ContextHeader: "# 退款政策\n## 申请条件"}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload["context_header"]; got != "# 退款政策\n## 申请条件" {
		t.Fatalf("context_header = %v, want the stored heading breadcrumb", got)
	}
}
