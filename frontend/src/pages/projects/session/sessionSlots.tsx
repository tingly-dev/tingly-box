// Tingly Box's parts of a folder session in @tingly/projects: the model a
// session launches with (its profile a second level in the same picker), the
// quota ring at the end of the composer's toolbar, and the quota card in the
// info rail. Projects knows a profile only as a name. A tier belongs to its
// profile, so picking another profile starts from the profile's default.
import type {SessionSlots} from '@tingly/projects';
import ModelProfileSelect from '@/components/claudeCode/ModelProfileSelect';
import QuotaCard from './QuotaCard';
import SessionQuotaRing from './SessionQuotaRing';

export const sessionSlots: SessionSlots = {
    launchPickers: ({value, onChange, disabled, variant}) => (
        <ModelProfileSelect disabled={disabled} outlined={variant === 'field'} profile={value.profile} model={value.model}
            onProfileChange={(profile) => onChange({profile, model: ''})}
            onModelChange={(model) => onChange({...value, model})}/>
    ),
    workerLaunchPickers: ({profileOverride, projectProfile, model, onChange, disabled}) => (
        <ModelProfileSelect disabled={disabled} profile={profileOverride ?? projectProfile} model={model}
            allowInherit inherited={profileOverride === null}
            onInherit={() => onChange(null, '')}
            onProfileChange={(profile) => onChange(profile, '')}
            onModelChange={(next) => onChange(profileOverride, next)}/>
    ),
    quotaRing: ({session, events}) => <SessionQuotaRing session={session} events={events}/>,
    railCards: ({thread, launch}) => <QuotaCard thread={thread} launch={launch}/>,
};
