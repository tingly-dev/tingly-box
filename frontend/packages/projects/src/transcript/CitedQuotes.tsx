import {Box, Typography} from '@mui/material';
import {fontMono, fontSizes} from '@tingly/ui/theme/fonts';
import {useEffect, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useTranscriptHost} from './context';
import type {TranscriptEntry} from './model';
import {citeKey, type QuotedMessage} from './citedQuote';
import {exactLabel, metaTime} from './timeMarks';

// A quote longer than this reads folded to its first lines; a click opens it.
const FOLD_CHARS = 240;
const FOLD_LINES = 3;

// useCited reads the cited messages through the host, once per set of ids;
// undefined until they arrive, or when the host cannot read them.
const useCited = (ids: string[]): TranscriptEntry[] | undefined => {
    const {cited} = useTranscriptHost();
    const key = ids.join(',');
    const [found, setFound] = useState<{key: string; entries: TranscriptEntry[]}>();
    useEffect(() => {
        if (!cited || !key) return;
        let live = true;
        cited(key.split(',')).then((entries) => live && setFound({key, entries})).catch(() => undefined);
        return () => {
            live = false;
        };
    }, [cited, key]);
    return found?.key === key ? found.entries : undefined;
};

const Quote = ({id, entry, fallback, missing = false}: {id: string; entry?: TranscriptEntry; fallback?: QuotedMessage; missing?: boolean}) => {
    const {t, i18n} = useTranslation();
    const {messageSource} = useTranscriptHost();
    const [open, setOpen] = useState(false);
    const text = (entry?.content ?? fallback?.text ?? '').trim();
    const long = text.length > FOLD_CHARS || text.split('\n').length > FOLD_LINES;
    const time = entry?.timestamp ? metaTime(entry.timestamp, i18n.language) : undefined;
    const source = entry ? (entry.imSource ? messageSource?.(entry) : entry.author) : undefined;
    const shortId = (entry?.id ?? citeKey(id)).slice(0, 8);
    const toggle = () => long && setOpen((v) => !v);
    return (
        <Box data-cited={shortId} sx={{pl: 1.5, borderLeft: 3, borderColor: 'divider', '& + &': {mt: 0.75}}}>
            <Box sx={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, color: 'text.secondary', fontSize: fontSizes.sm}}>
                <Box component="span" sx={{fontFamily: fontMono}}>m:{shortId}</Box>
                {time && <><span aria-hidden>·</span><Box component="time" dateTime={entry?.timestamp} title={exactLabel(entry?.timestamp ?? '', i18n.language)}>{time}</Box></>}
                {source && <><span aria-hidden>·</span><Box component="span" sx={{display: 'inline-flex', minWidth: 0}}>{source}</Box></>}
            </Box>
            {text && (
                    <Typography
                        variant="body2"
                        title={long && !open ? text : undefined}
                        onClick={toggle}
                        onKeyDown={long ? (e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), toggle()) : undefined}
                        role={long ? 'button' : undefined}
                        tabIndex={long ? 0 : undefined}
                        aria-expanded={long ? open : undefined}
                        sx={{
                            color: 'text.secondary', whiteSpace: 'pre-wrap', wordBreak: 'break-word', fontSize: fontSizes.md,
                            ...(long && {cursor: 'pointer'}),
                            ...(long && !open && {display: '-webkit-box', WebkitLineClamp: FOLD_LINES, WebkitBoxOrient: 'vertical', overflow: 'hidden'}),
                        }}
                    >
                        {text}
                    </Typography>
            )}
            {!text && missing && (
                <Typography variant="body2" sx={{color: 'text.secondary', fontSize: fontSizes.md}}>
                    {t('projects.transcript.citedMissing', {defaultValue: 'Not found among the user’s messages'})}
                </Typography>
            )}
            {fallback?.note && !entry?.context && (
                <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>{fallback.note}</Typography>
            )}
            {entry?.context && <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>{entry.context}</Typography>}
        </Box>
    );
};

// CitedQuotes shows the user's messages a coordinator's call cites, or a
// message to a thread quotes: each as a compact quote (its text, folded when
// long, with its time and where it was sent from), read through the host by
// id. quoted is what the message itself quotes, shown when the host cannot
// read the message (or until it has).
export const CitedQuotes = ({ids, quoted = [], label}: {ids: string[]; quoted?: QuotedMessage[]; label?: boolean}) => {
    const {t} = useTranslation();
    const {cited} = useTranscriptHost();
    const entries = useCited(ids);
    if (ids.length === 0) return null;
    return (
        <Box data-cited-quotes>
            {label !== false && (
                <Typography variant="caption" component="div" sx={{color: 'text.secondary', mb: 0.5}}>
                    {t('projects.transcript.cited', {defaultValue: 'The user’s own words, quoted to the thread'})}
                </Typography>
            )}
            {ids.map((id) => {
                const key = citeKey(id);
                const entry = entries?.find((e) => !!key && !!e.id?.startsWith(key));
                const fallback = quoted.find((q) => q.id.startsWith(key) || key.startsWith(q.id));
                // Missing only once the host has read the ids and found none.
                return <Quote key={id} id={id} entry={entry} fallback={fallback} missing={!!cited && entries !== undefined && !entry && !fallback}/>;
            })}
        </Box>
    );
};
