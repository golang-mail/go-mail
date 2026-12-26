const { test, expect, useApp, login, openMail } = require('../lib/app');

useApp();

const UID = 2;

async function addLabels(page, rt, names) {
  for (const [i, name] of names.entries()) {
    const def = await page.request.post(`${rt.baseURL}/api/labels`, { data: { name, color: ['#fbbc04', '#1a73e8', '#ea4335'][i % 3] } });
    expect(def.ok(), await def.text()).toBe(true);
    const res = await page.request.post(`${rt.baseURL}/api/mail/label`, {
      data: { account: rt.account, mailbox: 'INBOX', uid: UID, label: name, action: 'add' },
    });
    expect(res.ok(), await res.text()).toBe(true);
  }
}

test('label chips fold in the list and are removed only by their button', async ({ page, rt }) => {
  await login(page, rt);
  const names = ['a-bug', 'b-api', 'c-issue', 'd-mr', 'e-v3', 'f-v4'];
  await addLabels(page, rt, names);

  // List row: three chips, the rest behind "+N", all on one line.
  await page.goto(`${rt.baseURL}/#account=${rt.account}&mailbox=INBOX`);
  await page.reload();
  const row = page.locator(`.mail-row[data-uid="${UID}"]`);
  await expect(row.locator('.label-chip')).toHaveText(names.slice(0, 3));
  await expect(row.locator('.label-chip-more')).toHaveText('+3');

  // Hovering the chips shows author, subject and every label; leaving, or scrolling the list, hides them.
  const group = row.locator('.mail-chips');
  const popover = page.locator('#chip-popover');
  await group.dispatchEvent('mouseenter');
  await expect(popover.locator('.label-chip')).toHaveText(names);
  const mail = await (await page.request.get(`${rt.baseURL}/api/mail?account=${rt.account}&mailbox=INBOX&uid=${UID}`)).json();
  await expect(popover.locator('.chip-popover-subject')).toHaveText(mail.subject);
  await expect(popover.locator('.chip-popover-author')).toContainText(`${mail.from[0].MailboxName}@${mail.from[0].HostName}`);
  await group.dispatchEvent('mouseleave');
  await expect(popover).toHaveCount(0);
  await group.dispatchEvent('mouseenter');
  await expect(popover).toHaveCount(1);
  await page.locator('#mail-list-scroll').dispatchEvent('scroll');
  await expect(popover).toHaveCount(0);

  // Deep link: every label is shown, in its own colour rather than the fallback.
  await page.goto('about:blank');
  await page.goto(`${rt.baseURL}/#account=${rt.account}&mailbox=INBOX&uid=${UID}`);
  const chips = page.locator('#email-labels .label-chip');
  await expect(chips).toHaveCount(names.length);
  await expect(chips.first()).toHaveAttribute('style', /#fbbc04/);

  // Clicking the chip itself keeps the label; the button removes just that one.
  await chips.first().click();
  await expect(chips).toHaveCount(names.length);
  await chips.first().locator('.label-chip-x').click();
  await expect(chips).toHaveText(names.slice(1).map((n) => new RegExp(n)));
});

test('a label name is rendered as text', async ({ page, rt }) => {
  await login(page, rt);
  const name = '<img/src=x/onerror=window.__xss=1>';
  await addLabels(page, rt, [name]);
  await openMail(page, rt.account, 'INBOX', UID);
  await expect(page.locator('#email-labels .label-chip-text', { hasText: 'onerror' })).toHaveText(name);
  expect(await page.locator('#email-labels img').count()).toBe(0);
  expect(await page.evaluate(() => window.__xss)).toBeUndefined();
});
