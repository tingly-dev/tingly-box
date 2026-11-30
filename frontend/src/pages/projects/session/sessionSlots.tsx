// Tingly Box's parts of a folder session in @tingly/projects: the Claude
// Code profile and model tier a session launches with, the quota ring at the
// end of the composer's model row, and the quota card in the info rail.
// Projects knows a profile only as a name. A tier belongs to its profile, so
// picking another profile starts from the profile's default.
import type {SessionSlots} from '@tingly/projects';
import ModelSelect from '@/components/claudeCode/ModelSelect';
import ProfileSelect from '@/components/claudeCode/ProfileSelect';
import QuotaCard from './QuotaCard';
import SessionQuotaRing from './SessionQuotaRing';

export const sessionSlots: SessionSlots = {
    launchPickers: ({value, onChange, disabled}) => (
        <>
            <ProfileSelect disabled={disabled} value={value.profile} onChange={(profile) => onChange({profile, model: ''})}/>
            <ModelSelect disabled={disabled} profile={value.profile} value={value.model} onChange={(model) => onChange({...value, model})}/>
        </>
    ),
    workerLaunchPickers: ({profileOverride, projectProfile, model, onChange, disabled}) => (
        <>
            <ProfileSelect disabled={disabled} allowInherit inherited={profileOverride === null} value={profileOverride ?? projectProfile} onInherit={() => onChange(null, '')} onChange={(profile) => onChange(profile, '')}/>
            <ModelSelect disabled={disabled} profile={profileOverride ?? projectProfile} value={model} onChange={(next) => onChange(profileOverride, next)}/>
        </>
    ),
    quotaRing: ({session, events}) => <SessionQuotaRing session={session} events={events}/>,
    railCards: ({thread, launch}) => <QuotaCard thread={thread} launch={launch}/>,
};
