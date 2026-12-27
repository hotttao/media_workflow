package catalogmcp

import "testing"

func TestScopedRoles(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		write, agent, worker bool
	}{
		{"invoke_workflow_capability", true, true, false},
		{"get_job", false, true, false},
		{"claim_job_step", true, false, true},
		{"renew_job_step", true, false, true},
		{"stage_job_video_part", true, false, true},
		{"get_resource", false, true, true},
		{"complete_job_step", true, false, true},
		{"pause_job_step", true, false, true},
		{"publish_workflow_capability", true, false, false},
		{"resume_job", true, false, false},
		{"unknown_tool", false, false, false},
	} {
		for role, want := range map[string]bool{"agent": tc.agent, "worker": tc.worker} {
			p := principal{role: role}
			if p.permits(tc.name, tc.write) != want {
				t.Errorf("%s %s", tc.name, role)
			}
			p.readOnly = true
			if tc.write && p.permits(tc.name, tc.write) {
				t.Errorf("read grant: %s", tc.name)
			}
		}
	}
}
