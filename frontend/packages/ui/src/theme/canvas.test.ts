import { describe, expect, it } from 'vitest';
import createAppTheme from '.';
import type { ResolvedThemeMode } from './types';

const bodyColor = (mode: ResolvedThemeMode) => {
  const theme = createAppTheme(mode);
  const overrides = theme.components?.MuiCssBaseline?.styleOverrides as { body: { backgroundColor: string } };
  return [overrides.body.backgroundColor, theme.palette.background.paper];
};

describe('page canvas', () => {
  it.each(['light', 'dark', 'claude'] as const)('%s pages sit on the card surface', (mode) => {
    const [body, paper] = bodyColor(mode);
    expect(body).toBe(paper);
  });

  it('ds keeps its own misty background', () => {
    const [body, paper] = bodyColor('ds');
    expect(body).not.toBe(paper);
  });
});
