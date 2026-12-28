const {readinessAPI, requirement, scenarioDispatch, trustedForkPR} = require('./e2e-readiness.cjs');

async function admitTarget({github, context, core}, pinned = {}) {
  const {pr_number: number, head_sha: requestedSHA} = context.payload.inputs;
  if (!/^[1-9][0-9]*$/.test(number) || !Number.isSafeInteger(Number(number))) {
    throw new Error('pr_number must be a positive pull request number.');
  }
  if (requestedSHA && !/^[a-f0-9]{40}$/.test(requestedSHA)) {
    throw new Error('head_sha must be a full lowercase Git SHA.');
  }
  if (process.env.GITHUB_RUN_ATTEMPT !== '1') {
    throw new Error('Dispatch a new targeted run with the scenarios you want to retry.');
  }
  await scenarioDispatch({github, context, core});
  const expectedSHA = pinned.sha || requestedSHA;
  const {data: current} = await github.rest.pulls.get({...context.repo, pull_number: Number(number)});
  function checkHead(pr, sha) {
    if (pr.head.sha !== sha) throw new Error(`Stale PR head: expected ${sha}; current head is ${pr.head.sha}.`);
    if (pr.state !== 'open' || pr.draft) throw new Error('Targeted E2E requires an open, non-draft PR.');
  }
  checkHead(current, expectedSHA || current.head.sha);
  const config = process.env.KONNECT_ENVIRONMENT || '';
  if (!['', 'com', 'production', 'prod', 'tech'].includes(config)) throw new Error('Invalid Konnect environment.');
  let pr, environment;
  if (requirement(current, config).fork) {
    pr = await trustedForkPR(github, context, number, requestedSHA);
    ({environment} = requirement(pr, config));
  } else {
    const snapshot = await readinessAPI(github, context).snapshot(Number(number));
    ({pr, environment} = snapshot);
    checkHead(pr, current.head.sha);
    if (!snapshot.ready) throw new Error(snapshot.reason || 'The PR diff does not require E2E under normal CI.');
  }
  if (pinned.environment && (environment !== pinned.environment || pr.base.ref !== pinned.baseRef)) {
    throw new Error('The target Konnect environment or PR base branch changed. Dispatch a new targeted run.');
  }
  return {sha: pr.head.sha, base: pr.base.sha, baseRef: pr.base.ref, environment};
}

async function publishTargetAudit({github, context}) {
  const sha = process.env.AUDIT_SHA;
  const pr = Number(context.payload.inputs.pr_number);
  const {include: batches} = JSON.parse(process.env.AUDIT_MATRIX);
  const {owner, repo} = context.repo;
  const runURL = `${context.serverUrl}/${owner}/${repo}/actions/runs/${context.runId}`;
  const jobs = await github.paginate(github.rest.actions.listJobsForWorkflowRunAttempt, {
    owner, repo, run_id: context.runId, attempt_number: 1, per_page: 100,
  });
  const results = batches.map(({org, batch, scenarios}) => {
    const name = `Targeted E2E · ${org} · batch ${batch}`;
    const job = jobs.find(candidate => candidate.name === name);
    const conclusion = job?.conclusion || 'unreported';
    const label = `${org} / ${batch}`;
    const link = job ? `[${label}](${runURL}/job/${job.id})` : label;
    const selected = scenarios.map(scenario => '`' + scenario + '`').join(', ');
    return {conclusion, row: `| ${link} | ${selected} | ${conclusion} |`};
  });
  const prepare = process.env.AUDIT_PREPARE_RESULT;
  const targeted = process.env.AUDIT_TARGETED_RESULT;
  let outcome = 'Incomplete';
  if (prepare === 'cancelled' || targeted === 'cancelled') outcome = 'Cancelled';
  else if (prepare === 'failure' || targeted === 'failure' ||
           results.some(({conclusion}) => ['failure', 'timed_out'].includes(conclusion))) outcome = 'Failed';
  else if (prepare === 'success' && targeted === 'success' &&
           results.length && results.every(({conclusion}) => conclusion === 'success')) outcome = 'Passed';

  let body = [
    `### Targeted E2E · ${outcome}`,
    '',
    `PR revision: \`${sha}\` · Konnect: \`${process.env.AUDIT_ENVIRONMENT}\``,
    `Dispatched by \`${context.actor}\`.`,
    '',
    `[Workflow run, per-scenario results, and diagnostics](${runURL})`,
    '',
    'This result covers the selected scenarios. The full-suite requirement is tracked by **E2E Required**.',
    '',
    '| Organization / batch | Selected scenarios | Job result |',
    '| --- | --- | --- |',
  ].join('\n');
  for (const {row} of results) {
    if (body.length + row.length > 60000) {
      body += '\n\nSee the workflow run for the remaining batches.';
      break;
    }
    body += `\n${row}`;
  }
  await github.rest.issues.createComment({owner, repo, issue_number: pr, body});
}

module.exports = {admitTarget, publishTargetAudit};
