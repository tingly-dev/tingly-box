import type { NativeImageOutput } from '../ImageGenPlayground.types';

// Shared gateway constraints in internal/vision/imagegen/output.go. Provider
// limits (such as Codex's maximum duration) are checked after routing.
export function outputError(output: NativeImageOutput | undefined, masked: boolean, zh: boolean) {
    if (output?.format === 'gif') {
        if (!Number.isInteger(output.frames) || output.frames < 2 || output.frames > 16)
            return zh ? 'GIF 帧数须为 2–16 的整数' : 'Use 2–16 whole frames';
        if (!Number.isInteger(output.durationMs) || output.durationMs < 20)
            return zh ? '每帧时长须为至少 20 毫秒的整数' : 'Use a whole number of milliseconds, at least 20';
        if (masked) return zh ? '生成 GIF 前请移除参考图蒙版' : 'Remove the reference mask before generating a GIF';
    }
    if (output?.format === 'svg' && output.effort && !output.author?.trim())
        return zh ? '指定推理强度时请填写 SVG 编写模型' : 'Specify an SVG author model to set reasoning effort';
    return '';
}
