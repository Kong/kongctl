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

module.exports = {admitTarget};
