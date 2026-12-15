import { api } from '@/services/api';
import AmpConfigModal from './components/AmpConfigModal';
import { AgentPage, type AgentPageDescriptor } from './AgentPage';

const AMP_DOCS_URL = 'https://ampcode.com/manual';

const amp: AgentPageDescriptor = {
    scenario: 'amp',
    title: 'Amp',
    tooltipKey: 'scenarioPage.tooltip.amp',
    // amp.url points at the gateway root, and the credential is Amp's own API
    // key — neither the scenario URL nor the Tingly Box model token. The
    // modal shows the exact files; hide the misleading connection rows.
    connection: { apiKeyRow: false, baseUrlRow: false },
    clientConfigTool: 'amp',
    setup: {
        kind: 'auto',
        apply: async (t) => {
            try {
                const result = await api.applyAmpConfig();
                if (result.success) {
                    const files: string[] = [];
                    if (result.settingsResult?.created || result.settingsResult?.updated) {
                        files.push('~/.config/amp/settings.json');
                    }
                    if (result.secretsResult?.created || result.secretsResult?.updated) {
                        files.push('~/.local/share/amp/secrets.json');
                    }
                    return { success: true, files };
                }
                return { success: false, error: result.message || t('scenarioPage.unknownError') };
            } catch (err: any) {
                return { success: false, error: err?.message || t('ampConfig.applyFailed') };
            }
        },
        renderDialog: (slot) => (
            <AmpConfigModal
                open={slot.dialogOpen}
                onClose={slot.closeDialog}
                copyToClipboard={slot.copyToClipboard}
                showNotification={slot.showNotification}
            />
        ),
    },
    install: {
        installCommand: 'curl -fsSL https://ampcode.com/install.sh | bash',
        installDescriptionKey: 'scenarioPage.amp.installDescription',
        installActions: (t) => [
            { label: t('scenarioPage.amp.viewDocs'), href: AMP_DOCS_URL, variant: 'outlined', external: true },
        ],
    },
};

const UseAmpPage: React.FC = () => <AgentPage agent={amp} />;

export default UseAmpPage;
