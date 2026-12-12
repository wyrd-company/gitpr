// Shared by the intentional-release actions: reads action inputs, writes
// step outputs, and calls Intentional Release.

import { randomUUID } from "node:crypto";
import { appendFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";

// An answer that the same call would get again, such as a refusal.
export class FinalError extends Error {}

export const input = (name, { required = false } = {}) => {
  const value = (process.env[`INPUT_${name.toUpperCase()}`] ?? "").trim();
  if (required && value === "") {
    throw new FinalError(`Input required and not supplied: ${name}`);
  }
  return value;
};

export const setOutput = (name, value) => {
  const delimiter = `ghadelimiter_${randomUUID()}`;
  appendFileSync(
    process.env.GITHUB_OUTPUT,
    `${name}<<${delimiter}\n${value}\n${delimiter}\n`,
  );
};

// A workflow command's data escapes %, CR and LF.
const escapeData = (text) =>
  String(text)
    .replaceAll("%", "%25")
    .replaceAll("\r", "%0D")
    .replaceAll("\n", "%0A");
export const log = (text) => console.log(text);
export const notice = (text) => console.log(`::notice::${escapeData(text)}`);

// The service URL, which is also the OIDC token's audience. Only a loopback
// address may use plain HTTP, for tests.
export const serviceUrl = (text) => {
  const url = new URL(text);
  const loopback = ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname);
  if (url.protocol !== "https:" && !(loopback && url.protocol === "http:")) {
    throw new FinalError(`The service URL must use HTTPS: ${text}`);
  }
  return text.replace(/\/+$/, "");
};

const oidcToken = async (audience) => {
  const url = process.env.ACTIONS_ID_TOKEN_REQUEST_URL;
  const token = process.env.ACTIONS_ID_TOKEN_REQUEST_TOKEN;
  if (!url || !token) {
    throw new FinalError(
      "This job has no GitHub Actions OIDC token. Give it the permission id-token: write.",
    );
  }
  const response = await fetch(
    `${url}&audience=${encodeURIComponent(audience)}`,
    {
      headers: { Authorization: `bearer ${token}` },
      signal: AbortSignal.timeout(30_000),
    },
  );
  if (!response.ok) {
    throw new Error(`GitHub issued no OIDC token: HTTP ${response.status}`);
  }
  const { value } = await response.json();
  if (typeof value !== "string" || value === "") {
    throw new Error("GitHub issued no OIDC token: the response holds none");
  }
  return value;
};

const readBody = async (response) => {
  const text = await response.text();
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
};

// Posts body as JSON, minting an OIDC token on each request that needs one.
// Returns the first answer: any response but a 429 or 5xx. A
// 429, a 5xx or no response is no answer, so the call is sent again, waiting
// longer each time, until the deadline passes.
export const call = async ({
  service,
  path,
  body,
  deadline,
  authenticated = true,
  firstDelay = 2_000,
  maxDelay = 60_000,
  wait = sleep,
}) => {
  let delay = firstDelay;
  for (let attempt = 1; ; attempt += 1) {
    let missing;
    try {
      const headers = { "Content-Type": "application/json" };
      if (authenticated)
        headers.Authorization = `Bearer ${await oidcToken(service)}`;
      const response = await fetch(`${service}${path}`, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
        signal: AbortSignal.timeout(30_000),
      });
      if (response.status !== 429 && response.status < 500) {
        return { status: response.status, body: await readBody(response) };
      }
      missing = `HTTP ${response.status}`;
      const retryAfter = Number(response.headers.get("retry-after"));
      if (Number.isFinite(retryAfter) && retryAfter > 0) {
        delay = Math.max(delay, Math.min(retryAfter * 1_000, maxDelay));
      }
    } catch (error) {
      if (error instanceof FinalError) throw error;
      missing = error.message;
    }
    if (Date.now() + delay > deadline) {
      throw new Error(
        `Intentional Release did not answer ${path} after ${attempt} attempts. Last: ${missing}`,
      );
    }
    log(
      `Intentional Release did not answer ${path} (${missing}). Trying again in ${delay / 1_000}s.`,
    );
    await wait(delay);
    delay = Math.min(delay * 2, maxDelay);
  }
};

// The release check's name, as Intentional Release names its check run.
const releaseCheckName = "Intentional Release";

// The page of the release's current Intentional Release check run, where
// Retry and Abandon are. The check is on the commit the release's tag names,
// which is not this run's commit when a person dispatched it from a branch,
// so the tag is resolved first. Each Retry makes a new check run, so it is
// looked up by that commit and the check's name when it is needed, and the
// newest wins. Without a token that can read checks, or an answer, it is
// the commit's checks page, which lists the check.
export const releaseCheckUrl = async ({
  release,
  token = input("token"),
  fetchCheckRuns = fetch,
} = {}) => {
  const api = (process.env.GITHUB_API_URL || "https://api.github.com").replace(
    /\/+$/,
    "",
  );
  const server = (
    process.env.GITHUB_SERVER_URL || "https://github.com"
  ).replace(/\/+$/, "");
  const repository = process.env.GITHUB_REPOSITORY;
  const headers = {
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28",
  };
  if (token) headers.Authorization = `Bearer ${token}`;
  let sha = process.env.GITHUB_SHA;
  if (release) {
    try {
      const response = await fetchCheckRuns(
        `${api}/repos/${repository}/commits/${release.split("/").map(encodeURIComponent).join("/")}`,
        { headers, signal: AbortSignal.timeout(30_000) },
      );
      const commit = response.ok ? (await response.json())?.sha : undefined;
      if (typeof commit === "string" && /^[0-9a-f]{40,64}$/.test(commit))
        sha = commit;
    } catch {}
  }
  const commitChecks = `${server}/${repository}/commit/${sha}/checks`;
  try {
    const response = await fetchCheckRuns(
      `${api}/repos/${repository}/commits/${sha}/check-runs?check_name=${encodeURIComponent(releaseCheckName)}&filter=latest&per_page=100`,
      { headers, signal: AbortSignal.timeout(30_000) },
    );
    if (!response.ok) return commitChecks;
    const runs = (await response.json())?.check_runs ?? [];
    const latest = runs
      .filter(
        (run) =>
          run?.name === releaseCheckName &&
          Number.isSafeInteger(run.id) &&
          typeof run.html_url === "string" &&
          run.html_url.startsWith(`${server}/`),
      )
      .sort((a, b) => b.id - a.id)[0];
    return latest?.html_url ?? commitChecks;
  } catch {
    return commitChecks;
  }
};

// Says where to run the step again: the error annotation and the job's
// summary both link the current release check.
export const retryHint = async (what, options) => {
  const url = await releaseCheckUrl(options);
  const sentence = `To run this step again, press Retry at the top right of the Intentional Release check, which needs write access to the repository: ${url}`;
  console.log(
    `::error title=Retry on the Intentional Release check::${escapeData(`${what} ${sentence}`)}`,
  );
  if (process.env.GITHUB_STEP_SUMMARY) {
    appendFileSync(
      process.env.GITHUB_STEP_SUMMARY,
      `### ${what}\n\nTo run this step again, press **Retry** at the top right of the [Intentional Release check](${url}). Retry needs write access to the repository.\n`,
    );
  }
  return url;
};

export const describeRefusal = ({ status, body }) =>
  typeof body === "object" && body !== null && body.error
    ? `HTTP ${status} ${body.error}: ${body.detail}`
    : `HTTP ${status}: ${typeof body === "string" ? body : JSON.stringify(body)}`;

// Runs an action's main function, and fails the step with its error.
export const main = async (action) => {
  try {
    await action();
  } catch (error) {
    console.log(`::error::${escapeData(error.message)}`);
    process.exitCode = 1;
  }
};
