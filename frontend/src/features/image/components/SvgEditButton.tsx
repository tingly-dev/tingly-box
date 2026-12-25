import { lazy, Suspense, useState } from 'react';
import { Button } from '@mui/material';
import { IconCode } from '@tabler/icons-react';
import { tablerMui } from '@/components/icons';
import type { SelectedImage } from '../ImageGenPlayground.types';

const Code = tablerMui(IconCode);
const SvgEditor = lazy(() => import('./SvgEditor'));

export function SvgEditButton({ image, zh }: { image: SelectedImage; zh: boolean }) {
    const [open, setOpen] = useState(false);
    return <>
        <Button size="small" variant="outlined" startIcon={<Code />} onClick={() => setOpen(true)}>
            {zh ? '编辑源码' : 'Edit SVG'}
        </Button>
        {open && <Suspense fallback={null}>
            <SvgEditor image={image} zh={zh} onClose={() => setOpen(false)} />
        </Suspense>}
    </>;
}
