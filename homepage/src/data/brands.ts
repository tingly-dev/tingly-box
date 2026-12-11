import { pageLang, type Text } from '../ui/i18n';

// Agents, providers and IM channels shown on the homepage. Keep this list to
// what the product actually supports (see frontend/src/components/BrandIcons.tsx).
import anthropic from '@lobehub/icons-static-svg/icons/anthropic.svg?url';
import azure from '@lobehub/icons-static-svg/icons/azure-color.svg?url';
import baidu from '@lobehub/icons-static-svg/icons/baidu-color.svg?url';
import bedrock from '@lobehub/icons-static-svg/icons/bedrock-color.svg?url';
import cerebras from '@lobehub/icons-static-svg/icons/cerebras-color.svg?url';
import cherryStudio from '@lobehub/icons-static-svg/icons/cherrystudio-color.svg?url';
import claude from '@lobehub/icons-static-svg/icons/claude-color.svg?url';
import claudeCode from '@lobehub/icons-static-svg/icons/claudecode-color.svg?url';
import codex from '@lobehub/icons-static-svg/icons/codex-color.svg?url';
import cursor from '@lobehub/icons-static-svg/icons/cursor.svg?url';
import deepseek from '@lobehub/icons-static-svg/icons/deepseek-color.svg?url';
import doubao from '@lobehub/icons-static-svg/icons/doubao-color.svg?url';
import fireworks from '@lobehub/icons-static-svg/icons/fireworks-color.svg?url';
import gemini from '@lobehub/icons-static-svg/icons/gemini-color.svg?url';
import groq from '@lobehub/icons-static-svg/icons/groq.svg?url';
import hunyuan from '@lobehub/icons-static-svg/icons/hunyuan-color.svg?url';
import kimi from '@lobehub/icons-static-svg/icons/kimi.svg?url';
import lmstudio from '@lobehub/icons-static-svg/icons/lmstudio.svg?url';
import minimax from '@lobehub/icons-static-svg/icons/minimax-color.svg?url';
import mistral from '@lobehub/icons-static-svg/icons/mistral-color.svg?url';
import modelscope from '@lobehub/icons-static-svg/icons/modelscope-color.svg?url';
import nvidia from '@lobehub/icons-static-svg/icons/nvidia-color.svg?url';
import ollama from '@lobehub/icons-static-svg/icons/ollama.svg?url';
import openai from '@lobehub/icons-static-svg/icons/openai.svg?url';
import openclaw from '@lobehub/icons-static-svg/icons/openclaw-color.svg?url';
import opencode from '@lobehub/icons-static-svg/icons/opencode.svg?url';
import openrouter from '@lobehub/icons-static-svg/icons/openrouter-color.svg?url';
import pi from '@lobehub/icons-static-svg/icons/pi.svg?url';
import qwen from '@lobehub/icons-static-svg/icons/qwen-color.svg?url';
import siliconflow from '@lobehub/icons-static-svg/icons/siliconcloud-color.svg?url';
import stepfun from '@lobehub/icons-static-svg/icons/stepfun-color.svg?url';
import together from '@lobehub/icons-static-svg/icons/together-color.svg?url';
import vertex from '@lobehub/icons-static-svg/icons/vertexai-color.svg?url';
import vllm from '@lobehub/icons-static-svg/icons/vllm-color.svg?url';
import xai from '@lobehub/icons-static-svg/icons/xai.svg?url';
import mimo from '@lobehub/icons-static-svg/icons/xiaomimimo.svg?url';
import zhipu from '@lobehub/icons-static-svg/icons/zhipu-color.svg?url';

import dingtalk from '@app-assets/icons/dingtalk.svg?url';
import feishu from '@app-assets/icons/feishu.svg?url';
import telegram from '@app-assets/icons/telegram.svg?url';
import vscode from '@app-assets/icons/vscode.svg?url';
import wecom from '@app-assets/icons/wecom.svg?url';
import weixin from '@app-assets/icons/weixin.svg?url';
import xcode from '@app-assets/icons/xcode.svg?url';

export interface Brand {
  name: string;
  icon: string;
}

/**
 * A row-aligned block of logos. Each group fills its grid exactly: the number
 * of brands plus the closing "more" tile must be a multiple of the grid's
 * column count (2 for agents, 4 for providers) — the page warns in dev if not.
 */
export interface BrandGroup {
  label: Text;
  brands: Brand[];
  /** text of the closing "more" tile */
  more: Text;
}

export const AGENT_GROUPS: BrandGroup[] = [
  {
    label: { en: 'Coding agents', zh: '编程智能体' },
    brands: [
      { name: 'Claude Code', icon: claudeCode },
      { name: 'Codex', icon: codex },
      { name: 'OpenCode', icon: opencode },
      { name: 'Cursor', icon: cursor },
      { name: 'Pi', icon: pi },
      { name: 'DeepSeek Harness', icon: deepseek },
      { name: 'OpenClaw', icon: openclaw },
    ],
    more: { en: 'More agents', zh: '更多智能体' },
  },
  {
    label: { en: 'Apps & IDEs', zh: '应用与 IDE' },
    brands: [
      { name: 'Claude Desktop', icon: claude },
      { name: 'Xcode', icon: xcode },
      { name: 'VS Code', icon: vscode },
    ],
    more: { en: 'More apps', zh: '更多应用' },
  },
  {
    label: { en: 'Clients & SDKs', zh: '客户端与 SDK' },
    brands: [
      { name: 'Cherry Studio', icon: cherryStudio },
      { name: 'OpenAI SDK', icon: openai },
      { name: 'Anthropic SDK', icon: anthropic },
    ],
    more: { en: 'Any client', zh: '任意客户端' },
  },
];

export const PROVIDER_GROUPS: BrandGroup[] = [
  {
    label: { en: 'Model makers', zh: '模型厂商' },
    brands: [
      { name: 'Anthropic', icon: anthropic },
      { name: 'OpenAI', icon: openai },
      { name: 'Gemini', icon: gemini },
      { name: 'DeepSeek', icon: deepseek },
      { name: 'Qwen', icon: qwen },
      { name: 'Kimi', icon: kimi },
      { name: 'Zhipu', icon: zhipu },
      { name: 'MiniMax', icon: minimax },
      { name: 'xAI', icon: xai },
      { name: 'Mistral', icon: mistral },
      { name: 'Doubao', icon: doubao },
      { name: 'Hunyuan', icon: hunyuan },
      { name: 'StepFun', icon: stepfun },
      { name: 'Xiaomi MiMo', icon: mimo },
      { name: 'Baidu Qianfan', icon: baidu },
    ],
    more: { en: 'More models', zh: '更多模型' },
  },
  {
    label: { en: 'Cloud & inference', zh: '云与推理平台' },
    brands: [
      { name: 'Bedrock', icon: bedrock },
      { name: 'Azure', icon: azure },
      { name: 'Vertex AI', icon: vertex },
      { name: 'NVIDIA', icon: nvidia },
      { name: 'OpenRouter', icon: openrouter },
      { name: 'Groq', icon: groq },
      { name: 'SiliconFlow', icon: siliconflow },
      { name: 'ModelScope', icon: modelscope },
      { name: 'Fireworks', icon: fireworks },
      { name: 'Together', icon: together },
      { name: 'Cerebras', icon: cerebras },
    ],
    more: { en: 'Any compatible API', zh: '任意兼容 API' },
  },
  {
    label: { en: 'Self-hosted', zh: '自部署' },
    brands: [
      { name: 'Ollama', icon: ollama },
      { name: 'vLLM', icon: vllm },
      { name: 'LM Studio', icon: lmstudio },
    ],
    more: { en: 'SGLang, LocalAI, Jan…', zh: 'SGLang、LocalAI、Jan…' },
  },
];

export const AGENTS: Brand[] = AGENT_GROUPS.flatMap((g) => g.brands);
export const PROVIDERS: Brand[] = PROVIDER_GROUPS.flatMap((g) => g.brands);

// Remote-control channels. Slack and Discord are not shipped yet — add them
// back here once they are.
export const CHANNELS: Brand[] = [
  { name: 'Telegram', icon: telegram },
  { name: 'Weixin', icon: weixin },
  { name: 'WeCom', icon: wecom },
  { name: 'Feishu / Lark', icon: feishu },
  { name: 'DingTalk', icon: dingtalk },
];

// Names readers in China know a brand by; the rest keep their own name.
const ZH_NAMES: Record<string, string> = {
  Weixin: '微信', WeCom: '企业微信', 'Feishu / Lark': '飞书 / Lark', DingTalk: '钉钉',
  Qwen: '通义千问', Zhipu: '智谱', Doubao: '豆包', Hunyuan: '腾讯混元', StepFun: '阶跃星辰',
  'Xiaomi MiMo': '小米 MiMo', 'Baidu Qianfan': '百度千帆', SiliconFlow: '硅基流动', ModelScope: '魔搭',
};

/** A brand's name as the page's readers know it. */
export const localName = (name: string): string => (pageLang() === 'zh' ? ZH_NAMES[name] ?? name : name);

export const byName = (list: Brand[], name: string): Brand => {
  const found = list.find((b) => b.name === name);
  if (!found) throw new Error(`unknown brand: ${name}`);
  return found;
};
