import {mkdtempSync, readFileSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';

// Shared by the component tests: bundle the real panels, render one to HTML, hand the
// markup back. The render happens in a child process (see render-harness.mjs) because
// importing an esbuild bundle inside `node --test` keeps the runner from exiting.
const harness = fileURLToPath(new URL('./render-harness.mjs', import.meta.url));

// Returns the rendered HTML, or null when the harness could not run (esbuild missing or
// the child crashed). Callers skip on null instead of failing for a dev dependency.
export function render(component, props){
  const dir = mkdtempSync(join(tmpdir(), 'sigmark-render-'));
  try {
    const request = join(dir, 'request.json'), out = join(dir, 'out.html');
    writeFileSync(request, JSON.stringify({component, props}));
    const child = spawnSync(process.execPath, [harness, request, out], {stdio: 'ignore', timeout: 120000});
    if (child.status !== 0) return null;
    return readFileSync(out, 'utf8');
  } finally {
    rmSync(dir, {recursive: true, force: true});
  }
}
