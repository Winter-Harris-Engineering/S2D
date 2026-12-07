export type AzureCloud = 'public' | 'usgovernment' | 'china';

export const azureClouds = {
  public: { label: 'Azure Public (Commercial / GCC)', portal: 'https://portal.azure.com' },
  usgovernment: { label: 'Azure US Government (GCC High / DoD)', portal: 'https://portal.azure.us' },
  china: { label: 'Azure China (21Vianet)', portal: 'https://portal.azure.cn' },
} satisfies Record<AzureCloud, { label: string; portal: string }>;

export interface SSOSettings {
  configuration: { cloud: AzureCloud; enabled: boolean; tenantId: string; clientId: string };
  secretConfigured: boolean;
  secretAvailable: boolean;
  redirectUri: string;
  github?: GitHubSSOSettings;
}

export interface GitHubSSOSettings {
  configuration: { enabled: boolean; mode: 'public' | 'enterprise'; enterpriseUrl: string; clientId: string };
  secretConfigured: boolean;
  secretAvailable: boolean;
  redirectUri: string;
}

export function githubErrorMessage(search: string): string {
  const code = new URLSearchParams(search).get('githubError');
  const messages: Record<string, string> = {
    unavailable: 'GitHub sign-in is unavailable. Try again or ask an administrator.',
    configuration: 'GitHub sign-in needs an administrator to check its OAuth configuration.',
    expired: 'This sign-in expired or was already used. Start GitHub sign-in again.',
    denied: 'GitHub sign-in was denied. Start again or ask an administrator.',
    identity: 'GitHub sign-in could not be verified. Start again or ask an administrator.',
    profile: 'GitHub did not provide a verified primary email and name. Check your GitHub profile.',
    conflict: 'This email or GitHub identity is already associated with an account. Sign in with your existing S2D account, then connect GitHub from Account.',
  };
  return code ? Object.hasOwn(messages, code) ? messages[code] : 'GitHub sign-in failed. Start again.' : '';
}

export function navigateToGitHub(url: string) { window.location.assign(url); }

export function ssoErrorMessage(search: string): string {
  const code = new URLSearchParams(search).get('ssoError');
  const messages: Record<string, string> = {
    unavailable: 'Microsoft sign-in is unavailable. Try again or use your existing password account.',
    configuration: 'Microsoft sign-in needs an administrator to check the cloud, tenant, application, and client secret.',
    expired: 'This sign-in expired or was already used. Start Microsoft sign-in again.',
    denied: 'Microsoft sign-in was denied. Check your application assignment or ask an administrator.',
    identity: 'Microsoft sign-in could not be verified. Start again or ask an administrator.',
    profile: 'Microsoft did not supply a valid name and email. Ask your Entra administrator to check your profile and the email claim.',
    conflict: 'This email or Microsoft identity is already associated with an account. Sign in with your existing S2D account, then connect Microsoft from Account.',
  };
  return code ? Object.hasOwn(messages, code) ? messages[code] : 'Microsoft sign-in failed. Start again.' : '';
}

export function navigateToMicrosoft(url: string) { window.location.assign(url); }
