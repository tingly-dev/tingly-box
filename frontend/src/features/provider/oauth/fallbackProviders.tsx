import {Box} from '@mui/material';
import { oauthBrandColors } from '@/theme/brand';
import {Claude, Codex, Gemini, Google, Kimi, Qwen, Qoder, WorkBuddy, XAI, ZCode} from '@/components/BrandIcons';
import { iconSize } from '@tingly/ui/theme/iconSize';

export interface OAuthProvider {
    id: string;
    name: string;
    displayName: string;
    description: string;
    descriptionKey?: string;
    summaryKey?: string;
    icon: React.ReactNode;
    color: string;
    enabled?: boolean;
    hiddenFromPicker?: boolean;
    dev?: boolean;
    deviceCodeFlow?: boolean;
    // Some upstream OAuth apps (Anthropic's Claude Code CLI client, OpenAI's Codex
    // CLI client) only accept a redirect to this exact loopback port. Tingly-Box
    // starts a temporary local listener on it for the callback — see
    // ai/oauth/registry.go `CallbackPorts`.
    callbackPort?: number;
}

// This list lives in its own dialog-free module on purpose: it carries JSX icon
// nodes AND is imported by ConnectProviderDialog. When it was exported from
// OAuthDialog.tsx, that single import dragged the whole dialog component into
// the picker's eager chunk (see frontend/CLAUDE.md on module-level imports).

// Fallback hardcoded providers for development or when API is unavailable
export const FALLBACK_OAUTH_PROVIDERS: OAuthProvider[] = [
    {
        id: 'claude_code',
        name: 'Claude Code',
        displayName: 'Anthropic Claude Code',
        description: 'Access Claude Code models via OAuth',
        icon: <Claude size={32} grayscale={false}/>,
        color: oauthBrandColors.claude,
        enabled: true,
        callbackPort: 54545,
    },
    {
        id: 'gemini',
        name: 'Google Gemini CLI',
        displayName: 'Google Gemini CLI',
        description: 'Access Gemini CLI models via OAuth',
        icon: <Gemini size={32}/>,
        color: oauthBrandColors.gemini,
        enabled: true,
        // Keep the entry available for reauthorizing existing credentials.
        hiddenFromPicker: true,
    },
    {
        id: 'antigravity',
        name: 'Antigravity',
        displayName: 'Antigravity (Experimental)',
        description: 'Access Antigravity services via Google OAuth',
        icon: <Google size={32}/>,
        color: oauthBrandColors.antigravity,
        enabled: true,
    },
    {
        id: 'qwen_code',
        name: 'Qwen Code',
        displayName: 'Qwen Code',
        description: 'Access Qwen Code via device code flow',
        icon: <Qwen size={32}/>,
        color: oauthBrandColors.qwen,
        enabled: false,  // DISABLED: Aliyun WAF blocking OAuth requests
        deviceCodeFlow: true,
    },
    {
        id: 'codex',
        name: 'Codex / ChatGPT',
        displayName: 'OpenAI Codex / ChatGPT',
        description: 'Access OpenAI Codex via OAuth',
        icon: <Codex size={32} grayscale={false}/>,
        color: oauthBrandColors.codex,
        enabled: true,
        callbackPort: 1455,
    },
    {
        id: 'kimi_code',
        name: 'Kimi Code CN',
        displayName: 'Kimi Code CN (kimi.com)',
        description: 'Access Kimi Code with a kimi.com account via device code flow',
        icon: <Kimi size={32}/>,
        color: oauthBrandColors.kimi,
        enabled: true,
        deviceCodeFlow: true,
    },
    {
        id: 'kimi_code_intl',
        name: 'Kimi Code International',
        displayName: 'Kimi Code International (kimi.ai)',
        description: 'Access Kimi Code with a kimi.ai account via device code flow',
        icon: <Kimi size={32}/>,
        color: oauthBrandColors.kimi,
        enabled: true,
        deviceCodeFlow: true,
    },
    {
        id: 'xai',
        name: 'xAI Grok',
        displayName: 'xAI Grok',
        description: 'Access Grok via SuperGrok / X Premium+ OAuth login',
        icon: <XAI size={32}/>,
        color: oauthBrandColors.xai,
        enabled: true,
    },
    // ZCode / GLM Coding Plan. The sign-in is a login link: zcode.z.ai owns the
    // callback, so the URL can be opened on any device and the backend polls for
    // the outcome — the standard auth_url + session status path, no user code.
    {
        id: 'zcode_cn',
        name: 'ZCode CN',
        displayName: 'ZCode CN (智谱 BigModel)',
        description: 'Sign in with your BigModel account to use ZCode CN',
        icon: <ZCode size={32}/>,
        color: oauthBrandColors.zcode,
        enabled: true,
    },
    {
        id: 'zcode',
        name: 'ZCode International',
        displayName: 'ZCode International (Z.ai)',
        description: 'Sign in with your Z.ai account to use ZCode International',
        icon: <ZCode size={32}/>,
        color: oauthBrandColors.zcode,
        enabled: true,
    },
    {
        id: 'qoder', name: 'Qoder', displayName: 'Qoder International',
        description: 'Connect a Qoder international account.',
        icon: <Qoder size={32}/>, color: oauthBrandColors.qoder, enabled: true,
    },
    {
        id: 'qoder_cn', name: 'Qoder CN', displayName: 'Qoder CN',
        description: 'Connect a Qoder China account.',
        icon: <Qoder size={32}/>, color: oauthBrandColors.qoder, enabled: true,
    },
    // WorkBuddy (Tencent). Same login-link flow as ZCode: the site owns the
    // sign-in, the backend polls for the tokens. One card per account region;
    // CodeBuddy accounts sign in through the CN card.
    {
        id: 'workbuddy_cn',
        name: 'WorkBuddy CN',
        displayName: 'WorkBuddy / CodeBuddy CN',
        description: 'Connect your WorkBuddy / CodeBuddy CN account for everyday work with Tingly Box routing and tool extensions.',
        descriptionKey: 'workbuddyConnection.cnDescription',
        summaryKey: 'workbuddyConnection.cardSummary',
        icon: <WorkBuddy size={32}/>,
        color: oauthBrandColors.workbuddy,
        enabled: true,
    },
    {
        id: 'workbuddy',
        name: 'WorkBuddy',
        displayName: 'WorkBuddy (workbuddy.ai)',
        description: 'Connect your WorkBuddy international account for everyday work with Tingly Box routing and tool extensions.',
        descriptionKey: 'workbuddyConnection.globalDescription',
        summaryKey: 'workbuddyConnection.cardSummary',
        icon: <WorkBuddy size={32}/>,
        color: oauthBrandColors.workbuddy,
        enabled: true,
    },
    {
        id: 'mock',
        name: 'Mock',
        displayName: 'Mock OAuth',
        description: 'Test OAuth flow with mock provider',
        icon: <Box sx={{fontSize: iconSize.display}}>🧪</Box>,
        color: oauthBrandColors.generic,
        enabled: true,
        dev: true,
    },
    // Add more providers as needed
];
