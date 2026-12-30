import React from 'react';
import {
    OpenAI,
    Anthropic,
    Qwen,
    DeepSeek,
    Minimax,
    Zhipu,
    XAI,
    Mistral,
    Gemini,
    Kimi,
    OpenRouter,
    ClaudeCode,
    Claude,
    OpenCode,
    Google,
    Groq,
    Together,
    Fireworks,
    Cerebras,
    Perplexity,
    Cohere,
    Nvidia,
    Novita,
    DeepInfra,
    Hyperbolic,
    ModelScope,
    SiliconFlow,
    Stepfun,
    Xiaomimimo,
    Baidu,
    Tencent,
    WorkBuddy,
    Qoder,
    ZCode,
    IflytekCloud,
    Baichuan,
    Yi,
    Doubao,
    Aws,
    Bedrock,
    Azure,
    VertexAI,
    Codex,
    TinglyBox,
    Ollama,
    LMStudio,
    LocalAI,
    Jan,
    Vllm,
    SGLang,
    Amd,
    Lemonade,
    Vercel,
    Cloudflare,
    HuaweiCloud,
    LongCat,
    TypeSafe,
    Runcrate,
    CloudGPU,
    LlamaCpp,
    Omlx,
    RapidMlx,
} from './BrandIcons';
import type {SxProps, Theme} from '@mui/material';
import {Box} from '@mui/material';
import { radius } from '@tingly/ui/theme/radius';

interface BrandIconProps {
    size?: number;
    sx?: SxProps<Theme>;
    style?: React.CSSProperties;
    grayscale?: boolean;
    mono?: boolean;
}

// Icon mapping table: maps icon identifier from provider templates to React components
const iconMap: Record<string, React.FC<BrandIconProps>> = {
    // Core providers
    'openai': OpenAI,
    'anthropic': Anthropic,
    'qwen': Qwen,
    'deepseek': DeepSeek,
    'minimax': Minimax,
    'zhipu': Zhipu,
    'xai': XAI,
    'mistral': Mistral,
    'gemini': Gemini,
    'google': Google,
    'kimi': Kimi,
    'openrouter': OpenRouter,
    'claudecode': ClaudeCode,
    'claude': Claude,
    'opencode': OpenCode,
    'codex': Codex,
    'tinglybox': TinglyBox,
    'zcode': ZCode,
    'workbuddy': WorkBuddy,
    'qoder': Qoder,

    // Local inference servers
    'ollama': Ollama,
    'lm-studio': LMStudio,
    'lmstudio': LMStudio,
    'localai': LocalAI,
    'jan': Jan,
    'vllm': Vllm,
    'sglang': SGLang,
    'amd': Amd,
    'lemonade': Lemonade,
    'llamacpp': LlamaCpp,
    'llama.cpp': LlamaCpp,
    'llama-cpp': LlamaCpp,
    'omlx': Omlx,
    'rapid-mlx': RapidMlx,

    // Additional providers
    'vercel': Vercel,
    'cloudflare': Cloudflare,
    'huaweicloud': HuaweiCloud,
    'longcat': LongCat,
    'typesafe': TypeSafe,
    'groq': Groq,
    'together': Together,
    'fireworks': Fireworks,
    'cerebras': Cerebras,
    'perplexity': Perplexity,
    'cohere': Cohere,
    'nvidia': Nvidia,
    'novita': Novita,
    'deepinfra': DeepInfra,
    'hyperbolic': Hyperbolic,
    'modelscope': ModelScope,
    'siliconflow': SiliconFlow,
    'stepfun': Stepfun,
    'xiaomimimo': Xiaomimimo,
    'xiaomi': Xiaomimimo,  // Alias for xiaomimimo

    // Cloud platforms (Connect AI → Cloud section)
    'aws': Aws,
    'bedrock': Bedrock,
    'azure': Azure,
    'vertexai': VertexAI,
    'baidu': Baidu,
    'tencent': Tencent,
    'iflytek': IflytekCloud,
    'baichuan': Baichuan,
    'yi': Yi,
    'doubao': Doubao,

    // Aliases (for backward compatibility and alternative names)
    'chatgpt': Codex,
    'vercel-ai-gateway': Vercel,
    'cloudflare-ai-gateway': Cloudflare,
    'typesafe-ai': TypeSafe,
    'runcrate-ai': Runcrate,
    'cloudgpu-app': CloudGPU,
    'claude_code': ClaudeCode,
    'claude-code': ClaudeCode,
    'kimi_code': Kimi,
    'kimi_code_intl': Kimi,
    'qwen_code': Qwen,
    'zcode_cn': ZCode,
    'workbuddy_cn': WorkBuddy,
    'zai': Zhipu,
    'bigmodel': Zhipu,
    'z-ai': Zhipu,
    'dashscope': Qwen,
    'antigravity': Google,
    'googleapis': Gemini,
    'x-ai': XAI,
    'deepseek-com': DeepSeek,
    'mistral-ai': Mistral,
    'minimaxi-com': Minimax,
    'minimax-io': Minimax,
    'moonshot-ai': Kimi,
    'moonshot-cn': Kimi,
    'kimi-com-coding': Kimi,
    'volces-com': Doubao,
    'baidubce-com': Baidu,
    'xf-yun-com': IflytekCloud,
    'lingyiwanwu-com': Yi,
    'stepfun-com': Stepfun,
    'stepfun-ai': Stepfun,
    'siliconflow-cn': SiliconFlow,
    'siliconflow-com': SiliconFlow,
    'xiaomimimo-com': Xiaomimimo,
    'groq-com': Groq,
    'together-xyz': Together,
    'fireworks-ai': Fireworks,
    'cerebras-ai': Cerebras,
    'perplexity-ai': Perplexity,
    'cohere-com': Cohere,
    'nvidia-com': Nvidia,
    'novita-ai': Novita,
    'deepinfra-com': DeepInfra,
    'hyperbolic-xyz': Hyperbolic,
    'openrouter-ai': OpenRouter,
    'opencode-ai': OpenCode,
    'dashscope-cn': Qwen,
    'dashscope-intl': Qwen,
    'dashscope-cn-coding': Qwen,
    'dashscope-intl-coding': Qwen,
    'dashscope-cn-token': Qwen,
    'dashscope-intl-token': Qwen,
    'qwen-code': Qwen,
    'modelscope-cn': ModelScope,
    'z-ai-coding': Zhipu,
    'bigmodel-cn': Zhipu,
    'bigmodel-cn-coding': Zhipu,
    'volces-com-coding': Doubao,
    'baidubce-com-coding': Baidu,
};

// Fallback icon component for unknown providers
const FallbackIcon: React.FC<BrandIconProps> = ({size = 20, sx, style}) => {
    return (
        <Box
            sx={{
                width: size,
                height: size,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
                bgcolor: 'action.hover',
                borderRadius: radius.row,
                ...sx,
            }}
            style={style}
        >
            <Box
                sx={{
                    width: size * 0.5,
                    height: size * 0.5,
                    borderRadius: '50%',
                    bgcolor: 'text.disabled',
                }}
            />
        </Box>
    );
};

// Provider icon component that looks up the icon from the mapping table
const ProviderIcon = ({identifier, size = 20, sx, style, mono}: {identifier: string} & BrandIconProps) => {
    const iconKey = identifier.toLowerCase();
    const IconComponent = iconMap[iconKey];

    if (!IconComponent) {
        return <FallbackIcon size={size} sx={sx} style={style} />;
    }

    return <IconComponent size={size} sx={sx} style={style} grayscale={false} mono={mono} />;
};

export default ProviderIcon;
