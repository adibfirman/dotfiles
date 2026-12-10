// GitHub reads for the prs mod, through the gh CLI (the user's own login). Read only.
import { exec } from "herdr";
import { detailOf, normalize, runPrField, runPrNode } from "./model.js";

// The PR fields the list and the detail view show.
const FRAGMENT = `fragment P on PullRequest {
        url number title isDraft state mergedAt createdAt updatedAt
        headRefName baseRefName headRefOid
        repository { nameWithOwner }
        mergeable mergeStateStatus reviewDecision additions deletions
        reviews(last: 20) { nodes { state submittedAt author { login } commit { oid } } }
        reviewThreads(first: 100) { nodes { isResolved } }
        commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 50) { nodes {
          ... on CheckRun { name status conclusion detailsUrl }
          ... on StatusContext { context state targetUrl }
        } } } } } }
        author { login } labels(first: 10) { nodes { name color } } totalCommentsCount changedFiles
}`;

async function gh(args, timeout = 60_000) {
  const r = await exec("gh", args, { timeout }).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
  if (r.code !== 0) throw new Error((r.stderr || r.stdout || `gh exit ${r.code}`).trim().slice(0, 300));
  return r.stdout;
}

// The list call of one row answers in 1 to 5 seconds. A call that hangs must not hold the list for a minute.
const LIST_TIMEOUT_MS = 15_000;

/**
 * The PR of one row of a forge run, in its own call. The list asks all its rows at the same time: a row shows as
 * soon as GitHub answers it, and a failed call repeats for that row only. A row with a number (prNumber, from
 * `forge pr add`) gets that pull request. Any other row gets the newest PR (any state) of its branch.
 * Returns the pr, or null for a row with no pull request, with no repo, or with neither a branch nor a number.
 */
export async function fetchRunPr(row) {
  if (!row.repo || !(row.branch || row.prNumber)) return null;
  const out = await gh(["api", "graphql", "-f", `query=query { ${runPrField(row, 0)} }\n${FRAGMENT}`], LIST_TIMEOUT_MS);
  const node = runPrNode(JSON.parse(out).data?.r0);
  return node ? normalize(node) : null;
}

/**
 * The detail view's data for one PR: commits, files, checks with run time, the required flag, and their annotations, reviewers asked,
 * and the comments, reviews, and code threads of the activity list.
 */
export async function fetchPrDetail(pr) {
  const [owner, name] = pr.repo.split("/");
  const out = await gh(["api", "graphql", "-f", `query=${DETAIL}`, "-f", `owner=${owner}`, "-f", `name=${name}`, "-F", `number=${pr.number}`]);
  const node = JSON.parse(out).data?.repository?.pullRequest;
  if (!node) throw new Error(`No data for ${pr.repo}#${pr.number}`);
  return detailOf(node);
}

/**
 * The diff of each file of a PR, for the Files changed tab: [{ path, patch }]. One page of 100 files, the
 * same limit as the files of the detail query. patch is null for a binary file or a diff too large for GitHub.
 */
export async function fetchPrPatches(pr) {
  const out = await gh(["api", `repos/${pr.repo}/pulls/${pr.number}/files?per_page=100`]);
  return JSON.parse(out).map((f) => ({ path: f.filename, patch: f.patch ?? null }));
}

const DETAIL = `query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { pullRequest(number: $number) {
  changedFiles
  comments(last: 50) { nodes { body createdAt author { __typename login } } }
  reviewList: reviews(last: 50) { nodes { body state submittedAt author { __typename login } } }
  threads: reviewThreads(last: 50) { nodes { isResolved path line startLine originalLine originalStartLine
    comments(first: 20) { nodes { body createdAt diffHunk author { __typename login } } } } }
  commitList: commits(first: 100) { totalCount nodes { commit { oid messageHeadline committedDate author { name user { login } } } } }
  files(first: 100) { nodes { path additions deletions } }
  reviewRequests(first: 20) { nodes { requestedReviewer { ... on User { login } ... on Team { name } } } }
  head: commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 100) { nodes {
    ... on CheckRun { name status conclusion detailsUrl startedAt completedAt isRequired(pullRequestNumber: $number)
      annotations(first: 100) { nodes { path location { start { line } end { line } } annotationLevel title message } } }
    ... on StatusContext { context state targetUrl isRequired(pullRequestNumber: $number) }
  } } } } } }
} } }`;
