import { expect, it } from 'vitest';
import { svgError } from './svgSource';

it('accepts complete SVG documents and detects broken tags or missing namespaces', () => {
    const svg = '<svg xmlns="http://www.w3.org/2000/svg"><path/></svg>';
    expect(svgError(svg, true)).toBeNull();
    expect(svgError(svg.replace('/>', '>'), true)).toBeTruthy();
    expect(svgError('<svg/>', false)).toBeTruthy();
    expect(svgError('<html/>', false)).toBeTruthy();
});
