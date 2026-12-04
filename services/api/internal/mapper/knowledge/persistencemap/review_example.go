package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/knowledgemodel"
)

// ReviewExample converts a review example row.
func ReviewExample(row knowledgemodel.ReviewExample) types.ReviewExample {
	return types.ReviewExample{ID: row.ID, TenantID: row.TenantID, ProposalID: row.ProposalID, Outcome: row.Outcome,
		Question: row.Question, AIText: row.AIText, FinalText: row.FinalText, ReviewedBy: row.ReviewedBy,
		Priority: row.Priority, Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, DeletedAt: row.DeletedAt}
}

// ReviewExampleWithSync converts a listed review example with its sync job state.
func ReviewExampleWithSync(row knowledgemodel.ReviewExampleSync) types.ReviewExample {
	value := ReviewExample(row.ReviewExample)
	value.SyncState, value.SyncError = text(row.SyncState), text(row.SyncError)
	return value
}

// ReviewExampleRow converts a review example to its row.
func ReviewExampleRow(value types.ReviewExample) knowledgemodel.ReviewExample {
	return knowledgemodel.ReviewExample{ID: value.ID, TenantID: value.TenantID, ProposalID: value.ProposalID, Outcome: value.Outcome,
		Question: value.Question, AIText: value.AIText, FinalText: value.FinalText, ReviewedBy: value.ReviewedBy,
		Priority: value.Priority, Revision: value.Revision, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, DeletedAt: value.DeletedAt}
}
