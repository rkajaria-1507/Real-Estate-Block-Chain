/** Supabase Auth error codes to plain messages. Unknown codes get a generic line, never the raw text. */
const AUTH_MESSAGES: Record<string, string> = {
  invalid_credentials: 'That email and password do not match an account.',
  email_not_confirmed: 'Confirm your email address first: open the link we sent you.',
  over_request_rate_limit: 'Too many attempts. Wait a minute and try again.',
  over_email_send_rate_limit: 'We have just sent you an email. Wait a minute before asking for another.',
  user_not_found: 'We could not find an account with that email.',
  otp_expired: 'That link has expired or was already used. Ask for a new one.',
  same_password: 'Choose a password different from your current one.',
  weak_password: 'Choose a longer, less common password.',
  user_already_exists: 'An account with this email already exists. Sign in instead.',
  email_exists: 'An account with this email already exists. Sign in instead.',
  mfa_verification_failed: 'That code did not match. Check the time on your phone and try the newest code.',
  mfa_challenge_expired: 'The code expired. Enter the newest code from your app.',
  signup_disabled: 'Accounts can only be created from an invitation link.',
  session_not_found: 'Your session has ended. Sign in again.',
  reauthentication_needed: 'For your security, sign in again before changing your password.',
};

export function authMessage(
  code: string | undefined,
  fallback = 'That did not work. Please try again.',
): string {
  return (code && AUTH_MESSAGES[code]) || fallback;
}
