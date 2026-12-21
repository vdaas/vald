#!/usr/bin/env bash

#
# Copyright (C) 2019-2026 vdaas.org vald team <vald@vdaas.org>
#
# Licensed under the Apache License, Version 2.0 (the "License");
# You may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#    https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
set -euo pipefail

REPO="${REPO:-vdaas/vald}"
BRANCH="${BRANCH:-main}"
REQUIRED_STATUS_CHECKS="${REQUIRED_STATUS_CHECKS:-}"
ENABLE_IMMUTABLE_RELEASES="${ENABLE_IMMUTABLE_RELEASES:-true}"

MODE="--check"
if [ "$#" -gt 0 ]; then
	case "$1" in
		--check|--dry-run|--apply)
			MODE="$1"
			shift
			;;
		-h|--help)
			cat <<'EOF'
Usage: apply-openssf-settings.sh [--check | --dry-run | --apply]

Options:
  --check     Read-only audit of current GitHub repository settings (default)
  --dry-run   Print gh api mutations without changing remote settings
  --apply     Apply all OpenSSF repository & branch protection settings and verify

Environment variables:
  REPO                       Target owner/repo (default: vdaas/vald)
  BRANCH                     Protected branch (default: main)
  REQUIRED_STATUS_CHECKS     Comma-separated required status check contexts
                             (default: preserve existing contexts)
  ENABLE_IMMUTABLE_RELEASES  true|false (default: true)
EOF
			exit 0
			;;
		*)
			echo "ERROR: unknown option '$1' (expected --check, --dry-run, or --apply)" >&2
			exit 1
			;;
	esac
fi

if [ "$#" -gt 0 ]; then
	echo "ERROR: unexpected extra arguments: $*" >&2
	exit 1
fi

for cmd in gh jq; do
	if ! command -v "${cmd}" >/dev/null 2>&1; then
		echo "ERROR: required command '${cmd}' not found in PATH" >&2
		exit 1
	fi
done

if ! gh auth status >/dev/null 2>&1; then
	echo "ERROR: gh CLI is not authenticated (run 'gh auth login')" >&2
	exit 1
fi

case "${REPO}" in
	*/*)
		OWNER="${REPO%%/*}"
		NAME="${REPO##*/}"
		;;
	*)
		echo "ERROR: REPO must be in owner/repo format, got '${REPO}'" >&2
		exit 1
		;;
esac

resolve_status_checks_json() {
	if [ -n "${REQUIRED_STATUS_CHECKS}" ]; then
		printf '%s' "${REQUIRED_STATUS_CHECKS}" | jq -Rc '{contexts: (split(",") | map(gsub("^\\s+|\\s+$"; "")) | map(select(length > 0)))}'
	else
		# A null app_id allows any app. The update API represents that as -1.
		gh api "repos/${REPO}/branches/${BRANCH}/protection/required_status_checks" | jq -c '
			if .checks != null then
				{contexts: [], checks: [.checks[] | {context, app_id: (.app_id // -1)}]}
			else
				{contexts: (.contexts // [])}
			end'
	fi
}

print_live_summary() {
	local protection workflow_perms pvr immutable alerts repo_sec
	protection="$(gh api "repos/${REPO}/branches/${BRANCH}/protection" --jq '{
		required_pull_request_reviews: {
			dismiss_stale_reviews: .required_pull_request_reviews.dismiss_stale_reviews,
			require_code_owner_reviews: .required_pull_request_reviews.require_code_owner_reviews,
			require_last_push_approval: .required_pull_request_reviews.require_last_push_approval,
			required_approving_review_count: .required_pull_request_reviews.required_approving_review_count
		},
		required_status_checks: {
			strict: .required_status_checks.strict,
			contexts: .required_status_checks.contexts
		},
		enforce_admins: .enforce_admins.enabled,
		required_linear_history: .required_linear_history.enabled,
		allow_force_pushes: .allow_force_pushes.enabled,
		allow_deletions: .allow_deletions.enabled,
		required_conversation_resolution: .required_conversation_resolution.enabled,
		required_signatures: .required_signatures.enabled
	}' 2>/dev/null || echo '{"error":"unable to read branch protection"}')"
	workflow_perms="$(gh api "repos/${REPO}/actions/permissions/workflow" 2>/dev/null || echo '{"error":"unable to read actions workflow permissions"}')"
	pvr="$(gh api "repos/${REPO}/private-vulnerability-reporting" 2>/dev/null || echo '{"error":"unable to read private vulnerability reporting"}')"
	immutable="$(gh api "repos/${REPO}/immutable-releases" 2>/dev/null || echo '{"error":"unable to read immutable releases"}')"
	if gh api "repos/${REPO}/vulnerability-alerts" >/dev/null 2>&1; then
		alerts='{"enabled":true}'
	else
		alerts='{"enabled":false}'
	fi
	repo_sec="$(gh api "repos/${REPO}" --jq '.security_and_analysis // {}' 2>/dev/null || echo '{"error":"unable to read security_and_analysis"}')"

	jq -n \
		--arg repo "${REPO}" \
		--arg branch "${BRANCH}" \
		--argjson protection "${protection}" \
		--argjson workflow_permissions "${workflow_perms}" \
		--argjson vulnerability_alerts "${alerts}" \
		--argjson private_vulnerability_reporting "${pvr}" \
		--argjson immutable_releases "${immutable}" \
		--argjson security_and_analysis "${repo_sec}" \
		'{
			repo: $repo,
			branch: $branch,
			branch_protection: $protection,
			actions_workflow_permissions: $workflow_permissions,
			vulnerability_alerts: $vulnerability_alerts,
			private_vulnerability_reporting: $private_vulnerability_reporting,
			immutable_releases: $immutable_releases,
			security_and_analysis: $security_and_analysis
		}'

	cat <<'EOF'

Manual UI steps (no GitHub REST/GraphQL API exists):
  1. GHCR Packages ("Manage Actions access"): ensure each ghcr.io/vdaas/vald/vald-* package grants Actions Write access to vdaas/vald.
  2. OpenSSF Best Practices (#8059): update https://www.bestpractices.dev/en/projects/8059 after PR merge.
EOF
}

if [ "${MODE}" = "--check" ]; then
	echo "Auditing live OpenSSF settings for ${REPO} (${BRANCH})..."
	print_live_summary
	exit 0
fi

if ! STATUS_CHECKS_JSON="$(resolve_status_checks_json)"; then
	echo "ERROR: unable to resolve required status checks for ${REPO} (${BRANCH}); aborting without modifying repository settings" >&2
	exit 1
fi
RESTRICTIONS_JSON="$(gh api "repos/${REPO}/branches/${BRANCH}/protection" | jq -c '.restrictions | if . == null then null else {users: [.users[].login], teams: [.teams[].slug], apps: [.apps[].slug]} end')"
PROTECTION_PAYLOAD="$(jq -n --argjson status_checks "${STATUS_CHECKS_JSON}" --argjson restrictions "${RESTRICTIONS_JSON}" '{
	required_status_checks: ({strict: true} + $status_checks),
	enforce_admins: true,
	required_pull_request_reviews: {
		dismiss_stale_reviews: true,
		require_code_owner_reviews: true,
		required_approving_review_count: 2,
		require_last_push_approval: true
	},
	restrictions: $restrictions,
	required_linear_history: true,
	allow_force_pushes: false,
	allow_deletions: false,
	required_conversation_resolution: true
}')"

WORKFLOW_PERMS_PAYLOAD='{"default_workflow_permissions":"read","can_approve_pull_request_reviews":false}'
SECURITY_ANALYSIS_PAYLOAD='{
	"security_and_analysis": {
		"secret_scanning": {"status": "enabled"},
		"secret_scanning_push_protection": {"status": "enabled"},
		"secret_scanning_validity_checks": {"status": "enabled"},
		"secret_scanning_non_provider_patterns": {"status": "enabled"}
	}
}'

if [ "${MODE}" = "--dry-run" ]; then
	echo "[dry-run] Target: ${REPO} (${BRANCH})"
	echo "[dry-run] 1. gh api --method PUT repos/${REPO}/branches/${BRANCH}/protection <<'JSON'"
	echo "${PROTECTION_PAYLOAD}"
	echo "JSON"
	echo "[dry-run] 2. gh api --method POST repos/${REPO}/branches/${BRANCH}/protection/required_signatures"
	echo "[dry-run] 3. gh api graphql updateBranchProtectionRule(allowsForcePushes: false, bypassForcePushActorIds: []) for '${BRANCH}'"
	echo "[dry-run] 4. gh api --method PUT repos/${REPO}/actions/permissions/workflow <<< '${WORKFLOW_PERMS_PAYLOAD}'"
	echo "[dry-run] 5. gh api --method PUT repos/${REPO}/vulnerability-alerts"
	echo "[dry-run] 6. gh api --method PUT repos/${REPO}/private-vulnerability-reporting"
	echo "[dry-run] 7. gh api --method PATCH repos/${REPO} <<< '${SECURITY_ANALYSIS_PAYLOAD}'"
	if [ "${ENABLE_IMMUTABLE_RELEASES}" = "true" ]; then
		echo "[dry-run] 8. gh api --method PUT repos/${REPO}/immutable-releases"
	else
		echo "[dry-run] 8. skipped immutable-releases (ENABLE_IMMUTABLE_RELEASES=${ENABLE_IMMUTABLE_RELEASES})"
	fi
	exit 0
fi

echo "Applying OpenSSF GitHub repository settings to ${REPO} (${BRANCH})..."

printf '%s\n' "${PROTECTION_PAYLOAD}" | gh api --method PUT "repos/${REPO}/branches/${BRANCH}/protection" --input - >/dev/null
gh api --method POST "repos/${REPO}/branches/${BRANCH}/protection/required_signatures" >/dev/null

BPR_QUERY="$(cat <<'EOF'
query($owner:String!,$name:String!){repository(owner:$owner,name:$name){branchProtectionRules(first:20){nodes{id pattern}}}}
EOF
)"
BPR_ID="$(gh api graphql \
	-F owner="${OWNER}" \
	-F name="${NAME}" \
	-f query="${BPR_QUERY}" \
	| BRANCH="${BRANCH}" jq -r 'first(.data.repository.branchProtectionRules.nodes[] | select(.pattern == env.BRANCH) | .id) // empty')"

if [ -n "${BPR_ID}" ]; then
	BPR_MUTATION="$(cat <<'EOF'
mutation($id:ID!){updateBranchProtectionRule(input:{branchProtectionRuleId:$id,allowsForcePushes:false,bypassForcePushActorIds:[]}){branchProtectionRule{id}}}
EOF
)"
	gh api graphql \
		-F id="${BPR_ID}" \
		-f query="${BPR_MUTATION}" >/dev/null
else
	echo "::warning::Could not resolve GraphQL BranchProtectionRule ID for '${BRANCH}'; skipping bypassForcePushActorIds clear" >&2
fi

printf '%s\n' "${WORKFLOW_PERMS_PAYLOAD}" | gh api --method PUT "repos/${REPO}/actions/permissions/workflow" --input - >/dev/null
gh api --method PUT "repos/${REPO}/vulnerability-alerts" >/dev/null
gh api --method PUT "repos/${REPO}/private-vulnerability-reporting" >/dev/null
printf '%s\n' "${SECURITY_ANALYSIS_PAYLOAD}" | gh api --method PATCH "repos/${REPO}" --input - >/dev/null

if [ "${ENABLE_IMMUTABLE_RELEASES}" = "true" ]; then
	gh api --method PUT "repos/${REPO}/immutable-releases" >/dev/null
fi

echo "Applied OpenSSF GitHub repository settings. Verified live state:"
print_live_summary
