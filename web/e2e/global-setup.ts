// Builds the binary, makes the example repo and a second worktree, and starts the server. Its
// address and paths reach the tests through LR_E2E (JSON); the returned function stops it all.
import { execFileSync, spawn } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');

export interface E2E {
  url: string;
  port: number;
  bin: string;
  home: string;
  repo: string;
  wt: string;
  /** Commits on main and the feature branch, oldest first. */
  main: string;
  commits: string[];
}

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const s = createServer();
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address() as { port: number };
      s.close(() => ok(port));
    });
    s.on('error', fail);
  });
}

const git = (cwd: string, ...args: string[]) => execFileSync('git', args, { cwd, encoding: 'utf8' }).trim();
const write = (path: string, text: string) => {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, text);
};

export default async function setup() {
  const work = mkdtempSync(join(tmpdir(), 'local-review-e2e-'));
  const bin = join(work, 'local-review');
  execFileSync('go', ['build', '-o', bin, './cmd/local-review'], { cwd: root, stdio: 'inherit' });

  // The example repo, with a second commit on the branch and uncommitted work on top: a
  // re-indent (whitespace only), a real edit, an untracked file with a space in its name, and a
  // stack.conf listing the checked-out branch.
  const repo = join(work, 'tipcalc');
  execFileSync(join(root, 'docs/example/make-example.sh'), [repo], { stdio: 'ignore' });
  write(join(repo, 'README.md'), '# Tip calculator\n\nWorks out tips and splits bills.\n');
  git(repo, 'add', '-A');
  git(repo, 'commit', '-qm', 'Add a README');
  const calc = join(repo, 'src/main/kotlin/tips/TipCalculator.kt');
  write(calc, readFileSync(calc, 'utf8').replace('        val share = cents / people\n', '          val share = cents / people\n'));
  const split = join(repo, 'src/main/kotlin/tips/Split.kt');
  write(split, readFileSync(split, 'utf8') + '\n// TODO: round each share separately?\n');
  write(join(repo, 'notes/Read Me.md'), 'Remember to update the README.\n');
  write(join(repo, 'stack.conf'), 'trunk = main\nA | feature/split-bill | Split the bill\n');

  // A second worktree on its own branch: a 5000-line file with one uncommitted change, and a
  // binary file.
  const wt = join(work, 'tipcalc-wt');
  git(repo, 'worktree', 'add', '-q', '-b', 'perf', wt, 'main');
  const long = Array.from({ length: 5000 }, (_, i) => `    val v${i + 1} = ${i + 1} // line ${i + 1}`);
  write(join(wt, 'big/Long.kt'), `object Long {\n${long.slice(1, -1).join('\n')}\n}\n`);
  write(join(wt, 'assets/logo.bin'), '\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR');
  git(wt, 'add', '-A');
  git(wt, 'commit', '-qm', 'Add a long file');
  const longPath = join(wt, 'big/Long.kt');
  write(longPath, readFileSync(longPath, 'utf8').replace('val v2500 = 2500', 'val v2500 = 2501'));

  const port = await freePort();
  const home = join(work, 'home');
  const env = { ...process.env, LOCAL_REVIEW_HOME: home, NO_PROXY: '*', no_proxy: '*' };
  const server = spawn(bin, ['serve', '--no-open', '--base', 'main', '--port', String(port)], { cwd: repo, env, stdio: ['ignore', 'pipe', 'inherit'] });
  await new Promise<void>((ok, fail) => {
    let out = '';
    server.stdout!.on('data', (d: Buffer) => {
      out += d.toString();
      if (out.includes('(Ctrl-C to stop)')) ok();
    });
    server.on('exit', (code) => fail(new Error(`server exited (${code}): ${out}`)));
  });
  execFileSync(bin, ['serve', '--no-open', '--base', 'main', '--port', String(port)], { cwd: wt, env, stdio: 'ignore' });

  const state: E2E = {
    url: `http://127.0.0.1:${port}`, port, bin, home, repo, wt,
    main: git(repo, 'rev-parse', 'main'),
    commits: git(repo, 'log', '--reverse', '--format=%H', 'main..feature/split-bill').split('\n'),
  };
  process.env.LR_E2E = JSON.stringify(state);

  return async () => {
    server.kill('SIGINT');
    await new Promise((ok) => server.once('exit', ok));
    if (!process.env.KEEP) rmSync(work, { recursive: true, force: true });
  };
}
