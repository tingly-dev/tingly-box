import {Box, Typography} from '@mui/material';
import {fontMono, fontSizes} from '@tingly/ui/theme/fonts';
import {useEffect, useState} from 'react';
import type {ReactNode} from 'react';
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

// MessageQuote is one of the user's messages shown as a compact quote: its
// id, time and where it came from over its text, folded to its first lines
// when long (the whole on hover; a click opens it), and the system's note
// under it. The blockquote's rule and secondary text; no colour of its own.
export const MessageQuote = ({id, text: raw, at, source, note, missing = false}: {id: string; text: string; at?: string; source?: ReactNode; note?: ReactNode; missing?: boolean}) => {
    const {t, i18n} = useTranslation();
    const [open, setOpen] = useState(false);
    const text = raw.trim();
    const long = text.length > FOLD_CHARS || text.split('\n').length > FOLD_LINES;
    const time = at ? metaTime(at, i18n.language) : undefined;
    const shortId = citeKey(id).slice(0, 8);
    const toggle = () => long && setOpen((v) => !v);
    return (
        <Box data-cited={shortId} sx={{pl: 1.5, borderLeft: 3, borderColor: 'divider', '& + &': {mt: 0.75}}}>
            <Box sx={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, color: 'text.secondary', fontSize: fontSizes.sm}}>
                <Box component="span" sx={{fontFamily: fontMono}}>m:{shortId}</Box>
                {time && <><span aria-hidden>·</span><Box component="time" dateTime={at} title={exactLabel(at ?? '', i18n.language)}>{time}</Box></>}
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
            {note && <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>{note}</Typography>}
        </Box>
    );
};

// QuoteList is a run of quotes under a caption saying what they are.
export const QuoteList = ({label, children}: {label?: ReactNode; children: ReactNode}) => (
    <Box data-cited-quotes>
        {label && <Typography variant="caption" component="div" sx={{color: 'text.secondary', mb: 0.5}}>{label}</Typography>}
        {children}
    </Box>
);

// CitedQuotes shows the user's messages a coordinator's call cites, or a
// message to a thread quotes: each as a compact quote (its text, folded when
// long, with its time and where it was sent from), read through the host by
// id. quoted is what the message itself quotes, shown when the host cannot
// read the message (or until it has).
export const CitedQuotes = ({ids, quoted = [], label}: {ids: string[]; quoted?: QuotedMessage[]; label?: boolean}) => {
    const {t} = useTranslation();
    const {cited, messageSource} = useTranscriptHost();
    const entries = useCited(ids);
    if (ids.length === 0) return null;
    return (
        <QuoteList label={label !== false && t('projects.transcript.cited', {defaultValue: 'The user’s own words, quoted to the thread'})}>
            {ids.map((id) => {
                const key = citeKey(id);
                const entry = entries?.find((e) => !!key && !!e.id?.startsWith(key));
                const fallback = quoted.find((q) => q.id.startsWith(key) || key.startsWith(q.id));
                const source = entry ? (entry.imSource ? messageSource?.(entry) : entry.author) : undefined;
                // Missing only once the host has read the ids and found none.
                return (
                    <MessageQuote key={id} id={entry?.id ?? id} text={entry?.content ?? fallback?.text ?? ''} at={entry?.timestamp} source={source}
                        note={entry?.context ?? fallback?.note} missing={!!cited && entries !== undefined && !entry && !fallback}/>
                );
            })}
        </QuoteList>
    );
};
