import { defineConfig } from '@playwright/test';

// End-to-end tests against the real binary: e2e/global-setup.ts builds it, makes the example repo
// (plus a second worktree) in a temp dir and serves both on a free port with its own
// LOCAL_REVIEW_HOME. Tests share that server and run one at a time, in file order.
//
// PW_CHROMIUM points at a Chromium to use instead of Playwright's own download (local only).
export default defineConfig({
  testDir: 'e2e',
  testMatch: '*.spec.ts',
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 60_000,
  expect: { timeout: 5_000 },
  reporter: [['list']],
  globalSetup: './e2e/global-setup.ts',
  use: {
    trace: 'off',
    screenshot: 'off',
    video: 'off',
    viewport: { width: 1400, height: 900 },
    // The UI follows the browser's language until the user picks one; the specs find elements by
    // their Chinese text, so the browser is Chinese (08-i18n.spec.ts tries other languages).
    locale: 'zh-CN',
    launchOptions: process.env.PW_CHROMIUM ? { executablePath: process.env.PW_CHROMIUM } : {},
  },
});
