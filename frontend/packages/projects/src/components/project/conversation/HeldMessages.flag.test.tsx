import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../../../client';
import { HeldMessages } from './HeldMessages';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const held: ThreadEvent[] = [{ id: '1', thread_id: 't', kind: 'queued', content: 'do this instead', created_at: '2026-10-24T00:00:00Z', updated_at: '2026-10-24T00:00:00Z' }];

describe('HeldMessages with the default flags', () => {
    it('does not offer stopping the turn to send a held message', () => {
        render(<HeldMessages held={held} canInsert canInterrupt onInsert={vi.fn()} onInterrupt={vi.fn()} />);
        expect(screen.queryByLabelText('queue.interruptNow')).not.toBeInTheDocument();
        expect(screen.getByLabelText('queue.insertNow')).toBeInTheDocument();
    });
});
