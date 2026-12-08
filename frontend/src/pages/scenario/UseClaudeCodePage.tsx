import { useTranslation } from 'react-i18next';
import { applyClaudeConfig, applyContext1M, reapplyClaudeConfig } from './components/claudeCodeApply';
import ClaudeCodeConfigModal from './components/ClaudeCodeConfigModal';
import DuplicateMainProfileButton from './components/DuplicateMainProfileButton';
import { AgentPage, type AgentPageDescriptor, type AgentPageSlot } from './AgentPage';

const ClaudeCodeSetupDialog: React.FC<{ slot: AgentPageSlot }> = ({ slot }) => {
    const { t } = useTranslation();
    return (
        <ClaudeCodeConfigModal
            open={slot.dialogOpen}
            onClose={slot.closeDialog}
            slots={slot.slots}
            baseUrl={slot.baseUrl}
            rules={slot.rules}
            copyToClipboard={slot.copyToClipboard}
            onApplyWithPrefs={(prefs, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight) =>
                slot.runApply(() => applyClaudeConfig(t, prefs as Record<string, string>, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight))
            }
            onApplied={slot.closeApplied}
            isApplyLoading={slot.isApplyLoading}
            pendingContext1MChange={slot.pendingContext1MChange === null
                ? null
                : { enabled: slot.pendingContext1MChange, ruleUuid: slot.pendingContext1MRuleUuid }}
        />
    );
};

const claudeCode: AgentPageDescriptor = {
    scenario: 'claude_code',
    title: 'Claude Code',
    tooltipKey: 'scenarioPage.tooltip.claude_code',
    titleAddon: <DuplicateMainProfileButton />,
    connection: { compact: true, apiKeyRow: true, baseUrlRow: true },
    clientConfigTool: 'claude',
    context1M: true,
    slotRouting: { unifiedRuleUuid: 'builtin:claude_code:cc' },
    useProfileRow: true,
    setup: {
        kind: 'auto',
        apply: (t, ctx) => reapplyClaudeConfig(t, ctx),
        applyWithStatusLine: (t, ctx) => reapplyClaudeConfig(t, ctx, { installStatusLine: true }),
        applyContext1M,
        renderDialog: (slot) => <ClaudeCodeSetupDialog slot={slot} />,
    },
    install: {
        connectGuide: true,
        siteUrl: 'https://code.claude.com/docs/en/overview',
        installCommand: 'npm install -g @anthropic-ai/claude-code',
        installMirrorCommand: 'npm install -g @anthropic-ai/claude-code --registry=https://registry.npmmirror.com',
    },
};

const UseClaudeCodePage: React.FC = () => <AgentPage agent={claudeCode} />;

export default UseClaudeCodePage;
