package finalize_task

import (
	"errors"

	domain "media_agent/media_workflow/biz/domain/job"
	"media_agent/media_workflow/biz/workflow/reuse_task"
)

const TaskDefinitionName = "media_finalize_step_v1"

var ErrApprovalRequired = errors.New("approval required")

type Input struct {
	StepKey             string               `json:"step_key"`
	Candidates          []domain.Candidate   `json:"candidates"`
	OutputAssetKind     string               `json:"output_asset_kind"`
	ApprovalPolicy      string               `json:"approval_policy"`
	ReusePolicy         string               `json:"reuse_policy"`
	JobID               string               `json:"job_id"`
	SelectedCandidate   *domain.Candidate    `json:"selected_candidate,omitempty"`
	FingerprintIdentity *reuse_task.Identity `json:"fingerprint_identity,omitempty"`
	ReuseResult         *reuse_task.Output   `json:"reuse_result,omitempty"`
}

func selectCandidate(input Input) (domain.Candidate, error) {
	if len(input.Candidates) == 0 {
		return domain.Candidate{}, errors.New("capability returned no candidates")
	}
	var selected domain.Candidate
	if input.SelectedCandidate != nil {
		found := false
		for _, candidate := range input.Candidates {
			if candidate == *input.SelectedCandidate {
				selected, found = candidate, true
				break
			}
		}
		if !found {
			return domain.Candidate{}, errors.New("selected candidate is not in the current generation")
		}
	} else {
		if len(input.Candidates) > 1 || input.ApprovalPolicy == "always" {
			return domain.Candidate{}, ErrApprovalRequired
		}
		selected = input.Candidates[0]
	}
	if selected.URL == "" && selected.ObjectPath == "" && selected.Content == "" {
		return domain.Candidate{}, errors.New("candidate is empty")
	}
	return selected, nil
}
