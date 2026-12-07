import { afterEach, describe, expect, it, vi } from 'vitest';
import { githubErrorMessage, navigateToGitHub, navigateToMicrosoft, ssoErrorMessage } from './sso';

afterEach(() => vi.unstubAllGlobals());

describe('SSO helpers', () => {
  it('does not turn unrelated query data into an authentication failure', () => {
    expect(ssoErrorMessage('')).toBe('');
    expect(ssoErrorMessage('?ssoError=&error_description=private-provider-detail')).toBe('');
    expect(ssoErrorMessage('?error_description=private-provider-detail')).toBe('');
  });

  it('navigates using location.assign without contacting Microsoft in the test', () => {
    const assign = vi.fn();
    vi.stubGlobal('window', { location: { assign } });
    const url = 'https://login.microsoftonline.com/example/oauth2/v2.0/authorize?state=opaque';
    navigateToMicrosoft(url);
    expect(assign).toHaveBeenCalledExactlyOnceWith(url);
  });

  it('maps GitHub callback failures without exposing provider diagnostics', () => {
    expect(githubErrorMessage('')).toBe('');
    expect(githubErrorMessage('?githubError=&error_description=private')).toBe('');
    for (const code of ['unavailable', 'configuration', 'expired', 'denied', 'identity', 'profile', 'conflict']) {
      expect(githubErrorMessage(`?githubError=${code}&error_description=private`)).toBeTruthy();
      expect(githubErrorMessage(`?githubError=${code}`)).not.toContain('private');
    }
    expect(githubErrorMessage('?githubError=unknown')).toContain('failed');
    expect(githubErrorMessage('?githubError=__proto__')).toContain('failed');
  });

  it('navigates to the GitHub OAuth authorization URL', () => {
    const assign = vi.fn();
    vi.stubGlobal('window', { location: { assign } });
    navigateToGitHub('https://github.com/login/oauth/authorize?state=opaque');
    expect(assign).toHaveBeenCalledExactlyOnceWith('https://github.com/login/oauth/authorize?state=opaque');
  });
});
