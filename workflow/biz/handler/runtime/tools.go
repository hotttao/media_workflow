// Package runtime exposes the authorized job, delivery and lineage tools.
package runtime

import (
	"context"
	"errors"

	d "media_agent/workflow/biz/domain/runtime"
	"media_agent/workflow/biz/shared/catalog"
	engine "media_agent/workflow/biz/workflow/runtime"
)

func tool[I, O any](name, description string, write bool, fn func(context.Context, string, I) (O, error)) catalog.Tool {
	return catalog.Define(name, description, write, func(ctx context.Context, o string, in I) (O, error) {
		out, err := fn(ctx, o, in)
		if err != nil {
			for _, known := range []error{d.Invalid, d.Missing, d.Conflict, d.Inactive, d.Mismatch, d.Stale, d.Closed, d.BadImage, d.TooLarge} {
				if errors.Is(err, known) {
					return out, catalog.Fail(known.Error(), nil)
				}
			}
		}
		return out, err
	})
}
func Tools(repo d.Repository, source engine.CapabilitySource) []catalog.Tool {
	s := engine.Service{Repo: repo}
	return []catalog.Tool{
		tool("import_resource", "Validate an image attachment for a registered definition and save an immutable resource. Supply standard PNG, JPEG or GIF base64, at most 1 MiB and 12 megapixels.", true, s.Import),
		tool("get_resource", "Read resource metadata. evidence_kind identifies user_selection or worker_generated delivery. Neither verifies provider authorship. Set include_content to read bytes as base64. Reading content requires exactly one item. Prefer metadata and resource IDs for video.", false, s.Get),
		tool("list_resources", "Page through private resource metadata, optionally by definition. Use next_after for subsequent pages. Limit 1–100.", false, s.Resources),
		tool("retain_resource", "Pin an immutable resource under a stable consumer reference. Reusing a reference for different bytes or a different resource fails.", true, s.Retain),
		tool("release_resource", "Drop only the matching consumer reference, leaving the immutable resource and its history intact.", true, s.Release),
		tool("trace_resource", "Read upstream, downstream or both directions through selected outputs, with input and output ports. Depth defaults to 8, range 1–32. Up to 128 edges.", false, s.Trace),
		tool("invoke_workflow_capability", "Run a single available capability by key without a workflow version. Pass capability and inputs.images (resource IDs in port order). For video supply 2-8 JPEG/PNG resource IDs plus inputs.prompt. For interactive_image=true or automatic_image=true supply inputs.images (0-4 ordered JPEG/PNG resource IDs, [] for text only) and inputs.prompt (1-7500 characters). Only interactive images require a person to select the result. May submit to an external service. Reuse request_key only for identical retries. Poll get_job by job_id and read outputs.video or outputs.image when succeeded.", true, func(ctx context.Context, o string, in engine.Invocation) (d.Job, error) {
			return s.Invoke(ctx, o, in, source)
		}),
		tool("stage_job_video_part", "Device only. Stage one immutable MP4 chunk (1-524288 bytes). Index 0-63. Use the current lease. Returns the index.", true, s.Stage),
		tool("pause_job_step", "Device only. Pause a leased video or direct image job on login, payment or uncertain result. No automatic replay.", true, s.Pause),
		tool("resume_job", "Operator only. Resume a direct video or direct image job after a confirmed pre-upload login or browser pause.", true, s.Resume),
		tool("submit_job", "Run a published version using inputs.image, an existing image resource ID. May dispatch to bound workers. Poll get_job for results.", true, s.Submit),
		tool("get_job", "Inspect job progress, operation IDs, original inputs, selected intermediate outputs and final result.", false, s.Job),
		tool("list_jobs", "List private jobs and status by optional release. Use next_after for subsequent pages. Limit 1–100.", false, s.Jobs),
		tool("cancel_job", "Cancel an unfinished job and invalidate its active lease. External effects already started may still occur.", true, s.Cancel),
		tool("retry_job", "Explicitly start a new run for a failed or cancelled job on its original active version. External operations may incur new charges.", true, s.Retry),
		tool("claim_job_step", "Claim one step for a pull:device binding in this account, optionally specifying an exact job_id. Returns null if empty. If reconcile=true verify the prior operation_id before submitting any new work.", true, s.Claim),
		tool("renew_job_step", "Extend the current pull lease for 60 seconds. An expired or cancelled lease cannot be renewed.", true, s.Renew),
		tool("complete_job_step", "Deliver one PNG/JPEG/GIF attachment, a staged video with parts and sha256, or failed=true for a confirmed failure. Direct images require PNG/JPEG and evidence_kind=user_selection for interactive_image or worker_generated for automatic_image. Omit evidence_kind for other results and failures. Retry the original request_key after a lost reply. Unknown outcomes require reconciliation.", true, s.Complete),
	}
}
