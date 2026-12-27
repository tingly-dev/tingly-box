// Only inspect the detached document. Previews use image decoding, never inline markup.
export function svgError(source: string, zh: boolean): { message: string; line?: number } | null {
    const doc = new DOMParser().parseFromString(source, 'image/svg+xml');
    const error = doc.querySelector('parsererror');
    if (error) {
        const line = error.textContent?.match(/line\s+(\d+)/i)?.[1];
        if (line) return { line: Number(line), message: zh ? `第 ${line} 行附近有 XML 语法错误` : `XML syntax error near line ${line}` };
        return { message: zh ? 'XML 语法错误' : 'Invalid XML' };
    }
    const root = doc.documentElement;
    if (root.localName !== 'svg' || root.namespaceURI !== 'http://www.w3.org/2000/svg') {
        return { message: zh ? '请检查 svg 根元素和 xmlns 命名空间' : 'Check the svg root and xmlns namespace' };
    }
    return null;
}
