const { test, expect, useApp, login, openMail } = require('../lib/app');

useApp();

// UID 3 is e2e/fixtures/calendar-notice.eml: an HTML body plus an .ics part
// with no organizer, like HR-tool absence notifications.
test('an HTML mail with an informational calendar part renders as HTML', async ({ page, rt }) => {
  await login(page, rt);
  await openMail(page, 'Test', 'INBOX', 3);

  const body = page.locator('#mail-body');
  // The event card still shows.
  await expect(body).toContainText('Vacation - Test User', { timeout: 10_000 });

  // The HTML part renders in the sandboxed frame, not as escaped source.
  const frame = page.frameLocator('#mail-body iframe.mail-frame');
  await expect(frame.locator('body')).toContainText('Your request has been approved!');
  await expect(body).not.toContainText('<table');
  await expect(body).not.toContainText('<html');

  // No organizer means nobody to reply to.
  await expect(page.locator('#rsvp-accept-3')).toHaveCount(0);
});
