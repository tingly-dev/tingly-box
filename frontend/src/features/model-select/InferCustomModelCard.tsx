// A custom model on a builtin Infer provider (.design/infer-extension.md §0.6).
// It is the usual CustomModelCard; the name is looked up on this machine (an
// absolute .gguf path, a name under the Infer models folder, or org/repo in
// the Hugging Face cache). Found: it selects like any model and loads on the
// first request. Not found: the description line says so and a click explains
// what to enter instead of selecting.
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNotify } from '@/hooks/useNotify';
import type { Provider } from '@/types/provider';
import { inferApi, inferErrorText, type LocateResult } from '@/features/infer/inferApi';
import CustomModelCard from './CustomModelCard';

interface InferCustomModelCardProps {
    model: string;
    provider: Provider;
    isSelected: boolean;
    variant: 'localStorage' | 'backend' | 'selected';
    onEdit: () => void;
    onDelete: () => void;
    onSelect: () => void;
}

export const inferEngineOf = (provider: Provider): string => (provider.uuid === 'infer-mlx' ? 'mlx' : 'llama');

export default function InferCustomModelCard({ model, provider, onSelect, ...rest }: InferCustomModelCardProps) {
    const { t } = useTranslation();
    const notify = useNotify();
    const [loc, setLoc] = useState<LocateResult | null>(null);
    const engine = inferEngineOf(provider);

    useEffect(() => {
        let live = true;
        setLoc(null);
        inferApi.locate(model, engine)
            .then((r) => { if (live) setLoc(r); })
            .catch((err) => { if (live) setLoc({ model, found: false, installed: false, error: inferErrorText(err) }); });
        return () => { live = false; };
    }, [model, engine]);

    const missing = !!loc && !loc.found;
    return (
        <CustomModelCard
            {...rest}
            model={model}
            provider={provider}
            loading={!loc}
            description={missing ? t('infer.custom.notFound', { defaultValue: 'Not found' }) : undefined}
            onSelect={() => {
                if (!missing) {
                    onSelect();
                    return;
                }
                notify.warning([loc?.error, loc?.hint].filter(Boolean).join('. '));
            }}
        />
    );
}
