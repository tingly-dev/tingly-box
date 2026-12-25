import AmpConfigModal from './components/AmpConfigModal';
import { AgentPage, type AgentPageDescriptor } from './AgentPage';

// Amp is guided, not auto-configured: its model calls come from Amp's servers
// through Model Routing → Custom URL (see .design/amp.md), like Cursor.
const amp: AgentPageDescriptor = {
    scenario: 'amp',
    title: 'Amp',
    tooltipKey: 'scenarioPage.tooltip.amp',
    connection: { compact: true, apiKeyRow: true, baseUrlRow: true },
    setup: {
        kind: 'guide',
        renderDialog: (slot) => (
            <AmpConfigModal
                open={slot.dialogOpen}
                onClose={slot.closeDialog}
                baseUrl={slot.baseUrl}
                copyToClipboard={slot.copyToClipboard}
            />
        ),
    },
};

const UseAmpPage: React.FC = () => <AgentPage agent={amp} />;

export default UseAmpPage;
