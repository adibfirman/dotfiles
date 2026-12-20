// Optional Pi extension. Copy this file to ~/.pi/agent/extensions/ and /reload.
// Only quota fields already supplied with a reply leave the event handler.
import { randomUUID } from 'node:crypto';
import { mkdirSync, renameSync, unlinkSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

// Pi normalizes response headers to lower-case string keys. Missing, blank or
// malformed fields must never turn into a zero reading.
function number(value) {
  return typeof value === 'string' && /^\d+(?:\.\d+)?$/.test(value) ? Number(value) : NaN;
}

function add(reading, minutes, pct, reset) {
  const key = minutes === 300 ? 'fiveHour' : minutes === 10080 ? 'week' : null;
  if (!key || !Number.isFinite(pct) || pct < 0 || pct > 100 || !Number.isSafeInteger(reset)) return;
  const resets = reset * 1000;
  if (resets <= reading.at || resets > reading.at + (minutes + 5) * 60_000) return;
  reading[key] = { pct: Math.round(pct * 100) / 100, resets };
}

// ChatGPT subscriptions can use either provider. API-key responses without
// account quota fields must leave the previous reading untouched.
const codexProvider = provider => provider === 'openai' || provider === 'openai-codex';

export default function piQuotas(pi) {
  const account = process.env.PI_HERDR_ACCOUNT;
  if (account && !/^[a-z0-9][a-z0-9-]{0,23}$/.test(account)) return;
  const dir = join(homedir(), '.local', 'state', 'herdr-usage', 'quotas');

  function save(provider, reading, source = 'pi') {
    if (!reading.week && !reading.fiveHour) return;
    const file = join(dir, `${source}-${provider}${account ? '-' + account : ''}.json`);
    const temp = `${file}.${randomUUID()}`;
    try {
      mkdirSync(dir, { recursive: true, mode: 0o700 });
      writeFileSync(temp, JSON.stringify({ v: 1, source, provider, account: account || undefined, ...reading }),
        { flag: 'wx', mode: 0o600 });
      renameSync(temp, file);
    } catch {
      // The quota cache is optional. Don't interrupt the model's response.
      try { unlinkSync(temp); } catch {}
    }
  }

  pi.on('after_provider_response', ({ status, headers }, ctx) => {
    if (!(status >= 200 && status < 300) || !headers) return;
    const provider = ctx.model?.provider;
    const reading = { at: Date.now() };
    if (provider === 'anthropic' || provider === 'claude-bridge') {
      for (const [suffix, minutes] of [['5h', 300], ['7d', 10080]]) {
        const key = 'anthropic-ratelimit-unified-' + suffix;
        add(reading, minutes, number(headers[key + '-utilization']) * 100, number(headers[key + '-reset']));
      }
      // The bridge signs in through Claude Code independently of Pi's own provider.
      save('claude', reading, provider === 'claude-bridge' ? 'pi-bridge' : 'pi');
    } else if (codexProvider(provider) && !headers['x-codex-limit-name']) {
      // The default family reports the account. Other families can be model limits.
      for (const key of ['x-codex-primary', 'x-codex-secondary']) {
        add(reading, number(headers[key + '-window-minutes']), number(headers[key + '-used-percent']),
          number(headers[key + '-reset-at']));
      }
      save('codex', reading);
    }
  });

  // WebSocket responses have no HTTP headers. Pi also exposes structured
  // Codex events on transports that supply them.
  pi.on('provider_stream_event', ({ provider, data }) => {
    if (!codexProvider(provider) || data?.type !== 'codex.rate_limits') return;
    if ((data.metered_limit_name ?? data.limit_name ?? 'codex') !== 'codex') return;
    const reading = { at: Date.now() };
    for (const w of [data.rate_limits?.primary, data.rate_limits?.secondary]) {
      if (w) add(reading, w.window_minutes, w.used_percent, w.reset_at);
    }
    save('codex', reading);
  });
}
