package evolution_test

import "github.com/sipeed/picoclaw/pkg/evolution"

func externalRecord(r evolution.LearningRecord) evolution.LearningRecord {
	r.AgentID = "main"
	r.Audience = "shared"
	r.SourceProvider = "test-provider"
	r.SourceModel = "test-model"
	return r
}

func externalRecords(in []evolution.LearningRecord) []evolution.LearningRecord {
	if in == nil {
		return nil
	}
	out := make([]evolution.LearningRecord, len(in))
	for i, r := range in {
		out[i] = externalRecord(r)
	}
	return out
}
