// A Model Select card for a builtin Infer provider (.design/infer-extension.md
// §0.1). It is a plain ModelCard: an installed model selects like any other;
// one that is not installed says so in the card's description line, and a click
// opens InferInstallDialog (install with progress, then it is selected).
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import ModelCard from './ModelCard';
import InferInstallDialog from './InferInstallDialog';
import type { Provider } from '@/types/provider';
import type { CatalogEntry } from '@/features/infer/inferApi';
import { percent } from '@/features/infer/format';
import { inferJobs, isActive, useInferJobs } from '@/features/infer/jobStore';

interface InferModelCardProps {
    model: string;
    provider: Provider;
    entry?: CatalogEntry;
    isSelected: boolean;
    onClick: () => void;
}

export default function InferModelCard({ model, provider, entry, isSelected, onClick }: InferModelCardProps) {
    const { t } = useTranslation();
    const jobs = useInferJobs();
    const [open, setOpen] = useState(false);
    const installed = !!entry?.installed;
    const job = installed ? undefined : (jobs.find((j) => j.job.id && j.job.id === entry?.job) ?? inferJobs.byName(model))?.job;

    let description: string | undefined;
    if (!installed) {
        if (job && isActive(job.state)) {
            description = t('infer.card.installing', { defaultValue: 'Installing {{pct}}%', pct: percent(job.bytes_done ?? 0, job.bytes_total ?? 0) });
        } else if (job?.state === 'failed') {
            description = t('infer.card.failed', { defaultValue: 'Install failed' });
        } else if (job?.state === 'canceled') {
            description = t('infer.card.paused', { defaultValue: 'Paused' });
        } else {
            description = t('infer.card.notInstalled', { defaultValue: 'Not installed' });
        }
    }

    return (
        <>
            <ModelCard
                model={model}
                provider={provider}
                isSelected={isSelected}
                onClick={installed ? onClick : () => setOpen(true)}
                description={description}
            />
            {open && (
                <InferInstallDialog
                    model={model}
                    entry={entry}
                    onClose={() => setOpen(false)}
                    onInstalled={() => { setOpen(false); onClick(); }}
                />
            )}
        </>
    );
}
