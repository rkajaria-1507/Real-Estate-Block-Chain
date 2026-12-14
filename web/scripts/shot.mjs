// Usage: node scripts/shot.mjs <url> <out.png> [width] [height] [cookie=value]
import { chromium } from '@playwright/test';
const [url, out, w = '1440', h = '900', cookie] = process.argv.slice(2);
const browser = await chromium.launch({
  executablePath: process.env.CHROME_PATH || '/usr/bin/google-chrome',
});
const ctx = await browser.newContext({ viewport: { width: +w, height: +h }, deviceScaleFactor: 1 });
if (cookie) {
  const [name, ...rest] = cookie.split('=');
  await ctx.addCookies([{ name, value: rest.join('='), url: new URL(url).origin }]);
}
const page = await ctx.newPage();
await page.goto(url, { waitUntil: 'networkidle' });
await page.screenshot({ path: out, fullPage: true });
await browser.close();
