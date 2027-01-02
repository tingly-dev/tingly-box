import { iconSize } from '@tingly/ui/theme/iconSize';
import { Alert, AlertTitle, Box, Button, Checkbox, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, Link, Stack, Tab, Tabs, Tooltip, Typography } from '@mui/material';
import { Close as CloseIcon } from '@/components/icons';
import { InfoOutlined as InfoOutlinedIcon } from '@/components/icons';
import { VisibilityOutlined as VisibilityOutlinedIcon } from '@/components/icons';
import { RestartAlt as RestartAltIcon } from '@/components/icons';
import { History as HistoryIcon } from '@/components/icons';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { resolveLanguage } from '@/i18n';
import CodeBlock from '@/components/CodeBlock';
import { shouldIgnoreDialogClose } from './dialogClose';
import { ManualFileSection, type ManualFileTab } from './config/ManualFileSection';
import BackupRestoreDialog from './BackupRestoreDialog';
import ClaudeCodeQuickConfig, { CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY, CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES, coAuthoredBySettings } from './ClaudeCodeQuickConfig';
import type { ClaudeCodeDefaultMode, ClaudeCodePrefs } from './ClaudeCodeQuickConfig';
import type { AgentApplyResult } from './agentSetup';
import Context1MChangeBanner from './Context1MChangeBanner';
import { api } from '@/services/api';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

// Raw statusline script URLs in the tingly-box repo — the installers must
// download from the same source the JSON tab links below (they used to point
// at a placeholder your-repo URL).
const STATUSLINE_SCRIPT_URL = 'https://raw.githubusercontent.com/tingly-dev/tingly-box/refs/heads/main/internal/script/tingly-statusline.sh';
const STATUSLINE_SCRIPT_PS1_URL = 'https://raw.githubusercontent.com/tingly-dev/tingly-box/refs/heads/main/internal/script/tingly-statusline.ps1';


interface ClaudeCodeConfigModalProps {
    open: boolean;
    onClose: () => void;
    copyToClipboard: (text: string, label: string) => Promise<void>;
    // Apply the current quick-config prefs. The modal owns prefs state;
    // this callback is what writes them to ~/.claude/settings.json. The
    // returned AgentApplyResult is rendered in-modal so the user sees
    // which files were touched and where the backup landed.
    onApplyWithPrefs?: (prefs: ClaudeCodePrefs, installStatusLine: boolean, defaultMode: ClaudeCodeDefaultMode, showThinkingSummaries: boolean, coAuthoredBy: boolean, skipWebFetchPreflight?: boolean) => Promise<AgentApplyResult>;
    // A successful apply is handed here (the page closes the modal and toasts
    // the files); without it, success is shown in-modal like a failure.
    onApplied?: (result: AgentApplyResult) => void;
    isApplyLoading?: boolean;
    // Pending 1M context change, announced by a banner (the backend preview
    // reads the saved rule)
    pendingContext1MChange?: { enabled: boolean; ruleUuid?: string } | null;
}

type MainTab = 'quick' | 'manual';

// Modal-local copy that doesn't fit either `claudeCode.*` (English-only
// today) or QuickConfig's bundled text. One flat map per language, picked at
// render time, keeps this file self-contained and easy to tune.
const MODAL_TEXT = {
    zh: {
        tabQuick: '自动配置',
        tabManual: '手动',
        previewButton: '预览生成的 env',
        resetTooltip: '重置为 tb 推荐默认值',
        previewTitle: '预览 — 将写入 ~/.claude/settings.json 的 env 段',
        applySuccess: '配置已写入',
        applyFailure: '应用失败',
        createdLabel: '创建',
        updatedLabel: '更新',
        backupLabel: '已备份至',
    },
    en: {
        tabQuick: 'Apply Config',
        tabManual: 'Manual',
        previewButton: 'Preview generated env',
        resetTooltip: 'Reset to tb-recommended defaults',
        previewTitle: 'Preview — env block written to ~/.claude/settings.json',
        applySuccess: 'Configuration applied',
        applyFailure: 'Apply failed',
        createdLabel: 'Created',
        updatedLabel: 'Updated',
        backupLabel: 'Backup saved to',
    },
    ru: {
        tabQuick: 'Автонастройка',
        tabManual: 'Вручную',
        previewButton: 'Предпросмотр создаваемых переменных',
        resetTooltip: 'Сбросить к рекомендованным значениям tb',
        previewTitle: 'Предпросмотр — блок env, который будет записан в ~/.claude/settings.json',
        applySuccess: 'Конфигурация применена',
        applyFailure: 'Не удалось применить',
        createdLabel: 'Создано',
        updatedLabel: 'Обновлено',
        backupLabel: 'Резервная копия сохранена в',
    },
} as const;

// Helper to generate common Node.js script for writing config files
const generateNodeScript = (settingsPath: string, configPayload: Record<string, any>) => {
    return `const fs = require("fs");
const path = require("path");
const os = require("os");

const homeDir = os.homedir();
const targetPath = path.join(homeDir, "${settingsPath}");

// Create directory if needed
const targetDir = path.dirname(targetPath);
if (!fs.existsSync(targetDir)) {
    fs.mkdirSync(targetDir, { recursive: true });
}

const config = ${JSON.stringify(configPayload, null, 4)};

let existing = {};
if (fs.existsSync(targetPath)) {
    const content = fs.readFileSync(targetPath, "utf-8");
    try { existing = JSON.parse(content); } catch (e) {}
}

const merged = targetPath.includes("settings.json")
    ? { ...existing, ...config }
    : { ...existing, ...config };

fs.writeFileSync(targetPath, JSON.stringify(merged, null, 2));
console.log("Config written to", targetPath);`;
};

const ClaudeCodeConfigModal: React.FC<ClaudeCodeConfigModalProps> = ({
    open,
    onClose,
    copyToClipboard,
    onApplyWithPrefs,
    onApplied,
    isApplyLoading = false,
    pendingContext1MChange,
}) => {
    const { t, i18n } = useTranslation();
    const modalText = MODAL_TEXT[resolveLanguage(i18n.language)];
    const [mainTab, setMainTab] = React.useState<MainTab>('quick');
    const [previewOpen, setPreviewOpen] = React.useState(false);
    const [backupDialogOpen, setBackupDialogOpen] = React.useState(false);
    // Bumped after a restore so the dialog re-reads what is applied now.
    const [configReloadKey, setConfigReloadKey] = React.useState(0);
    const [applyResult, setApplyResult] = React.useState<AgentApplyResult | null>(null);
    const [installStatusLine, setInstallStatusLine] = React.useState(true);
    const [defaultMode, setDefaultMode] = React.useState<ClaudeCodeDefaultMode>('auto');
    const [showThinkingSummaries, setShowThinkingSummaries] = React.useState(CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES);
    const [skipWebFetchPreflight, setSkipWebFetchPreflight] = React.useState<boolean | undefined>(undefined);
    const [coAuthoredBy, setCoAuthoredBy] = React.useState(CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY);
    const [isConfigLoading, setIsConfigLoading] = React.useState(false);

    // Prefs is the single source of truth for both tabs. On open they are what
    // ~/.claude/settings.json holds (tb's defaults for a first apply), with the
    // model slots and window the rules give now: the backend works them out
    // (POST /config/claude/preview), the page keeps no copy of the rules.
    const [prefs, setPrefs] = React.useState<ClaudeCodePrefs>({});
    React.useEffect(() => {
        if (!open) {
            setPrefs({});
            setDefaultMode('auto');
            setShowThinkingSummaries(CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES);
            setCoAuthoredBy(CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY);
            setSkipWebFetchPreflight(undefined);
            setInstallStatusLine(true);
            setApplyResult(null);
            setIsConfigLoading(false);
            setBackupDialogOpen(false);
            return;
        }

        let active = true;
        setIsConfigLoading(true);
        void Promise.all([api.getAppliedClaudeConfig(), api.previewClaudeConfig()]).then(([applied, preview]) => {
            if (!active) return;
            if (preview?.success) {
                setPrefs(preview.preferences || {});
            } else {
                setApplyResult({ success: false, error: preview?.error || 'Failed to load the Claude Code configuration' });
            }
            if (applied?.success && applied.exists) {
                setDefaultMode((applied.defaultMode || 'auto') as ClaudeCodeDefaultMode);
                setShowThinkingSummaries(applied.showThinkingSummaries ?? CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES);
                setCoAuthoredBy(applied.coAuthoredBy ?? CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY);
                setSkipWebFetchPreflight(applied.skipWebFetchPreflight ?? undefined);
                setInstallStatusLine(!!applied.installStatusLine);
            } else {
                setDefaultMode('auto');
                setShowThinkingSummaries(CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES);
                setCoAuthoredBy(CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY);
                setSkipWebFetchPreflight(undefined);
                setInstallStatusLine(true);
                if (applied?.success === false) {
                    setApplyResult({ success: false, error: applied.error || 'Failed to load the applied Claude Code configuration' });
                }
            }
        }).finally(() => {
            if (active) setIsConfigLoading(false);
        });

        return () => {
            active = false;
        };
    }, [open, configReloadKey]);

    // Editing prefs after a previous Apply invalidates the success state —
    // hide the old alert so the user can tell their next Apply hasn't run yet.
    const setPrefsAndClearResult = React.useCallback((next: ClaudeCodePrefs) => {
        setPrefs(next);
        setApplyResult(null);
    }, []);

    const setDefaultModeAndClearResult = React.useCallback((next: ClaudeCodeDefaultMode) => {
        setDefaultMode(next);
        setApplyResult(null);
    }, []);

    const setShowThinkingSummariesAndClearResult = React.useCallback((next: boolean) => {
        setShowThinkingSummaries(next);
        setApplyResult(null);
    }, []);

    const setCoAuthoredByAndClearResult = React.useCallback((next: boolean) => {
        setCoAuthoredBy(next);
        setApplyResult(null);
    }, []);

    const claudeJsonConfig = { hasCompletedOnboarding: true };

    // Env map for both the manual tab (display/copy) and the preview dialog:
    // what an apply of prefs writes, worked out by the backend (rules' slots
    // and window), pointed at this page's address for copy-paste use.
    const [envConfig, setEnvConfig] = React.useState<Record<string, string>>({});
    React.useEffect(() => {
        if (!open || Object.keys(prefs).length === 0) return;
        let active = true;
        const timer = setTimeout(() => {
            void api.previewClaudeConfig({ preferences: prefs as Record<string, string> }).then(preview => {
                if (active && preview?.success) setEnvConfig(preview.env || {});
            });
        }, 250);
        return () => {
            active = false;
            clearTimeout(timer);
        };
    }, [open, prefs]);

    const settingsConfig = React.useMemo(
        () => ({ env: envConfig, defaultMode, showThinkingSummaries, ...(skipWebFetchPreflight === undefined ? {} : { skipWebFetchPreflight }), ...coAuthoredBySettings(coAuthoredBy) }),
        [envConfig, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight],
    );

    const generateSettingsConfig = React.useCallback(() => {
        return JSON.stringify(settingsConfig, null, 2);
    }, [settingsConfig]);

    const generateSettingsScriptWindows = React.useCallback(() => {
        const nodeCode = generateNodeScript('.claude/settings.json', settingsConfig);
        return `# PowerShell - Run in PowerShell
@"
${nodeCode}
"@ | node`;
    }, [settingsConfig]);

    const generateSettingsScriptUnix = React.useCallback(() => {
        const nodeCode = generateNodeScript('.claude/settings.json', settingsConfig);
        return `# Bash - Run in terminal
node -e '${nodeCode.replace(/'/g, "'\\''")}'`;
    }, [settingsConfig]);

    const generateClaudeJsonConfig = React.useCallback(() => {
        return JSON.stringify(claudeJsonConfig, null, 2);
    }, [claudeJsonConfig]);

    const generateScriptWindows = React.useCallback(() => {
        const nodeCode = generateNodeScript('.claude.json', claudeJsonConfig);
        return `# PowerShell - Run in PowerShell
@"
${nodeCode}
"@ | node`;
    }, [claudeJsonConfig]);

    const generateScriptUnix = React.useCallback(() => {
        const nodeCode = generateNodeScript('.claude.json', claudeJsonConfig);
        return `# Bash - Run in terminal
node -e '${nodeCode.replace(/'/g, "'\\''")}'`;
    }, [claudeJsonConfig]);

    const generateStatusLineConfig = React.useCallback(() => {
        return JSON.stringify({
            statusLine: { type: 'command', command: '~/.claude/tingly-statusline.sh' },
        }, null, 2);
    }, []);

    const generateStatusLineScriptWindows = React.useCallback(() => {
        const downloadUrl = STATUSLINE_SCRIPT_PS1_URL;
        const nodeCode = `const fs = require("fs");
const path = require("path");
const os = require("os");
const https = require("https");

const homeDir = os.homedir();
const statusLineDir = path.join(homeDir, ".claude", "scripts");
const statusLinePath = path.join(statusLineDir, "tingly-statusline.ps1");

if (!fs.existsSync(statusLineDir)) {
    fs.mkdirSync(statusLineDir, { recursive: true });
}

const file = fs.createWriteStream(statusLinePath);
https.get("${downloadUrl}", (response) => {
    response.pipe(file);
    file.on('finish', () => {
        file.close();
        console.log("Status line script installed to:", statusLinePath);
        console.log("Add this to your PowerShell profile:\\n. ~/.claude/scripts/tingly-statusline.ps1");
    });
}).on('error', (err) => {
    fs.unlink(statusLinePath, () => {});
    console.error("Error downloading status line script:", err.message);
});`;
        return `# PowerShell - Run in PowerShell
@"
${nodeCode}
"@ | node`;
    }, []);

    const generateStatusLineScriptUnix = React.useCallback(() => {
        const downloadUrl = STATUSLINE_SCRIPT_URL;
        const nodeCode = `const fs = require("fs");
const path = require("path");
const os = require("os");
const https = require("https");

const homeDir = os.homedir();
const statusLineDir = path.join(homeDir, ".claude", "scripts");
const statusLinePath = path.join(statusLineDir, "tingly-statusline.sh");

if (!fs.existsSync(statusLineDir)) {
    fs.mkdirSync(statusLineDir, { recursive: true });
}

const file = fs.createWriteStream(statusLinePath);
https.get("${downloadUrl}", (response) => {
    response.pipe(file);
    file.on('finish', () => {
        file.close();
        fs.chmodSync(statusLinePath, '755');
        console.log("Status line script installed to:", statusLinePath);
        console.log("Add this to your shell profile (~/.bashrc, ~/.zshrc, etc.):\\nsource ~/.claude/scripts/tingly-statusline.sh");
    });
}).on('error', (err) => {
    fs.unlink(statusLinePath, () => {});
    console.error("Error downloading status line script:", err.message);
});`;
        return `# Bash - Run in terminal
node -e '${nodeCode.replace(/'/g, "'\\''")}'`;
    }, []);

    const handleApply = async (installStatusLine: boolean) => {
        if (!onApplyWithPrefs) return;
        const result = await onApplyWithPrefs(prefs, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight);
        if (result.success && onApplied) {
            onApplied(result);
            return;
        }
        setApplyResult(result);
    };

    const handleResetDefaults = React.useCallback(() => {
        void api.previewClaudeConfig({ defaults: true }).then(preview => {
            if (preview?.success) setPrefsAndClearResult(preview.preferences || {});
        });
        setDefaultModeAndClearResult('auto');
        setShowThinkingSummariesAndClearResult(CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES);
        setCoAuthoredByAndClearResult(CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY);
        setSkipWebFetchPreflight(false);
    }, [setCoAuthoredByAndClearResult, setDefaultModeAndClearResult, setPrefsAndClearResult, setShowThinkingSummariesAndClearResult]);

    const canApply = !!onApplyWithPrefs;

    // Shared "manual setup" link line for the statusline tab descriptions —
    // points at the real repo script (same URL the installers download from).
    const statuslineManualSetup = (
        <Typography variant="body2" sx={{
            color: "text.secondary"
        }}>
            {t('claudeCode.statusLine.manualSetup')}{' '}
            <Link
                href={STATUSLINE_SCRIPT_URL}
                target="_blank"
                rel="noopener noreferrer"
            >
                {t('claudeCode.statusLine.downloadLink')}
            </Link>
        </Typography>
    );

    const statuslineTabs: ManualFileTab[] = [
        {
            label: 'JSON',
            value: 'json',
            code: generateStatusLineConfig(),
            language: 'json',
            filename: 'Add statusLine config to ~/.claude/settings.json',
            copyLabel: 'statusLine config',
            maxHeight: 200,
            minHeight: 150,
            description: (
                <>
                    <Typography variant="body2" sx={{ mb: 1 }}>
                        {t('claudeCode.statusLine.jsonDescription')}
                    </Typography>
                    <Typography
                        variant="body2"
                        sx={{
                            color: "text.secondary",
                            mb: 1
                        }}>
                        {t('claudeCode.statusLine.addToSettingsJson')}
                    </Typography>
                    {statuslineManualSetup}
                </>
            ),
        },
        {
            label: 'Windows',
            value: 'windows',
            code: generateStatusLineScriptWindows(),
            language: 'js',
            filename: 'PowerShell script to install status line',
            copyLabel: 'Status line script',
            maxHeight: 280,
            minHeight: 280,
            description: (
                <>
                    <Typography variant="body2" sx={{ mb: 1 }}>
                        {t('claudeCode.statusLine.description')}
                    </Typography>
                    {statuslineManualSetup}
                </>
            ),
        },
        {
            label: 'Linux/macOS',
            value: 'unix',
            code: generateStatusLineScriptUnix(),
            language: 'js',
            filename: 'Bash script to install status line',
            copyLabel: 'Status line script',
            maxHeight: 280,
            minHeight: 280,
            description: (
                <>
                    <Typography variant="body2" sx={{ mb: 1 }}>
                        {t('claudeCode.statusLine.description')}
                    </Typography>
                    {statuslineManualSetup}
                </>
            ),
        },
    ];

    return (
        <>
            <Dialog
                open={open}
                // Intentional UX-consistency fix: guard backdrop clicks only
                // (via shouldIgnoreDialogClose), so Escape closes this modal
                // just like the Codex/Dsh/OpenCode config modals.
                onClose={(_event, reason) => {
                    if (shouldIgnoreDialogClose(reason)) return;
                    onClose();
                }}
                maxWidth="lg"
                fullWidth
                slotProps={{
                    paper: { sx: { borderRadius: radius.card, maxHeight: '90vh' } }
                }}
            >
                <DialogTitle sx={{ pb: 1, borderBottom: 1, borderColor: 'divider' }}>
                    <Box sx={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 2 }}>
                        <Box sx={{ minWidth: 0 }}>
                            <Typography variant="h6" sx={{
                                fontWeight: 600
                            }}>
                                {t('claudeCode.modal.title')}
                            </Typography>
                            <Typography
                                variant="body2"
                                sx={{
                                    color: "text.secondary",
                                    mt: 0.5
                                }}>
                                {t('claudeCode.modal.subtitle')}
                            </Typography>
                        </Box>
                        <Tooltip title={modalText.resetTooltip} arrow>
                            <IconButton size="small" onClick={handleResetDefaults} sx={{ mt: 0.25 }}>
                                <RestartAltIcon fontSize="small" />
                            </IconButton>
                        </Tooltip>
                    </Box>
                    <Tabs
                        value={mainTab}
                        onChange={(_, v) => setMainTab(v)}
                        sx={{ mt: 1.5, minHeight: 36, '& .MuiTab-root': { minHeight: 36, py: 0.5, textTransform: 'none' } }}
                    >
                        <Tab label={modalText.tabQuick} value="quick" />
                        <Tab label={modalText.tabManual} value="manual" />
                    </Tabs>
                </DialogTitle>

                <DialogContent sx={{ p: 3 }}>
                    {pendingContext1MChange != null && (
                        <Context1MChangeBanner enabled={pendingContext1MChange.enabled} clientName="Claude Code" />
                    )}

                    {applyResult && (
                        <Alert
                            severity={applyResult.success ? 'success' : 'error'}
                            sx={{ mb: 2 }}
                            action={
                                <IconButton size="small" onClick={() => setApplyResult(null)} aria-label="dismiss">
                                    <CloseIcon fontSize="small" />
                                </IconButton>
                            }
                        >
                            <AlertTitle sx={{ mb: applyResult.success ? 0.5 : 0 }}>
                                {applyResult.success ? modalText.applySuccess : modalText.applyFailure}
                            </AlertTitle>
                            {applyResult.success ? (
                                <Box sx={{ fontSize: fontSizes.md }}>
                                    {(applyResult.createdFiles?.length ?? 0) > 0 && (
                                        <Box sx={{ mt: 0.5 }}>
                                            <Typography variant="caption" sx={{ fontWeight: 600 }}>{modalText.createdLabel}:</Typography>
                                            {applyResult.createdFiles!.map(f => (
                                                <Typography key={f} variant="caption" sx={{ display: 'block', fontFamily: fontMono, pl: 1 }}>{f}</Typography>
                                            ))}
                                        </Box>
                                    )}
                                    {(applyResult.updatedFiles?.length ?? 0) > 0 && (
                                        <Box sx={{ mt: 0.5 }}>
                                            <Typography variant="caption" sx={{ fontWeight: 600 }}>{modalText.updatedLabel}:</Typography>
                                            {applyResult.updatedFiles!.map(f => (
                                                <Typography key={f} variant="caption" sx={{ display: 'block', fontFamily: fontMono, pl: 1 }}>{f}</Typography>
                                            ))}
                                        </Box>
                                    )}
                                    {(applyResult.backupPaths?.length ?? 0) > 0 && (
                                        <Box sx={{ mt: 0.5 }}>
                                            <Typography variant="caption" sx={{ fontWeight: 600 }}>{modalText.backupLabel}:</Typography>
                                            {applyResult.backupPaths!.map(f => (
                                                <Typography key={f} variant="caption" sx={{ display: 'block', fontFamily: fontMono, pl: 1, color: 'text.secondary' }}>{f}</Typography>
                                            ))}
                                        </Box>
                                    )}
                                </Box>
                            ) : (
                                <Typography variant="body2">{applyResult.error}</Typography>
                            )}
                        </Alert>
                    )}

                    {mainTab === 'quick' && isConfigLoading && (
                        <Box sx={{ display: 'flex', justifyContent: 'center', py: 8 }}>
                            <CircularProgress size={28} />
                        </Box>
                    )}

                    {mainTab === 'quick' && !isConfigLoading && (
                        <ClaudeCodeQuickConfig
                            prefs={prefs}
                            setPrefs={setPrefsAndClearResult}
                            defaultMode={defaultMode}
                            setDefaultMode={setDefaultModeAndClearResult}
                            showThinkingSummaries={showThinkingSummaries}
                            setShowThinkingSummaries={setShowThinkingSummariesAndClearResult}
                            skipWebFetchPreflight={skipWebFetchPreflight ?? false}
                            setSkipWebFetchPreflight={value => { setSkipWebFetchPreflight(value); setApplyResult(null); }}
                            coAuthoredBy={coAuthoredBy}
                            setCoAuthoredBy={setCoAuthoredByAndClearResult}
                        />
                    )}

                    {mainTab === 'manual' && (
                        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                            {/* settings.json section */}
                            <ManualFileSection
                                heading={t('claudeCode.step1')}
                                copyToClipboard={copyToClipboard}
                                tabs={[
                                    {
                                        label: 'JSON',
                                        value: 'json',
                                        code: generateSettingsConfig(),
                                        language: 'json',
                                        filename: 'Add the env section into ~/.claude/settings.json',
                                        copyLabel: 'settings.json',
                                        maxHeight: 280,
                                        minHeight: 280,
                                    },
                                    {
                                        label: 'Windows',
                                        value: 'windows',
                                        code: generateSettingsScriptWindows(),
                                        language: 'js',
                                        filename: 'PowerShell script to setup ~/.claude/settings.json',
                                        copyLabel: 'Windows script',
                                        maxHeight: 280,
                                        minHeight: 280,
                                    },
                                    {
                                        label: 'Linux/macOS',
                                        value: 'unix',
                                        code: generateSettingsScriptUnix(),
                                        language: 'js',
                                        filename: 'Bash script to setup ~/.claude/settings.json',
                                        copyLabel: 'Unix script',
                                        maxHeight: 280,
                                        minHeight: 280,
                                    },
                                ]}
                            />

                            {/* .claude.json section */}
                            <ManualFileSection
                                heading={t('claudeCode.step2')}
                                copyToClipboard={copyToClipboard}
                                tabs={[
                                    {
                                        label: 'JSON',
                                        value: 'json',
                                        code: generateClaudeJsonConfig(),
                                        language: 'json',
                                        filename: 'Set hasCompletedOnboarding as true into ~/.claude.json',
                                        copyLabel: '.claude.json',
                                        maxHeight: 120,
                                        minHeight: 80,
                                    },
                                    {
                                        label: 'Windows',
                                        value: 'windows',
                                        code: generateScriptWindows(),
                                        language: 'js',
                                        filename: 'PowerShell script to setup ~/.claude.json',
                                        copyLabel: 'Windows script',
                                        maxHeight: 120,
                                        minHeight: 80,
                                    },
                                    {
                                        label: 'Linux/macOS',
                                        value: 'unix',
                                        code: generateScriptUnix(),
                                        language: 'js',
                                        filename: 'Bash script to setup ~/.claude.json',
                                        copyLabel: 'Unix script',
                                        maxHeight: 120,
                                        minHeight: 80,
                                    },
                                ]}
                            />

                            {/* Status Line section */}
                            <ManualFileSection
                                heading={t('claudeCode.step3')}
                                copyToClipboard={copyToClipboard}
                                tabs={statuslineTabs}
                            />
                        </Box>
                    )}

                    {/* Status line checkbox — visible on both tabs */}
                    <Box sx={{ mt: 2, pt: 2, borderTop: 1, borderColor: 'divider' }}>
                        <FormControlLabel
                            control={
                                <Checkbox
                                    checked={installStatusLine}
                                    onChange={(e) => setInstallStatusLine(e.target.checked)}
                                    size="small"
                                />
                            }
                            label={
                                <Stack direction="row" spacing={0.5} sx={{
                                    alignItems: "center"
                                }}>
                                    <Typography variant="body2">Install Tingly-Box Claude Code status line</Typography>
                                    <Tooltip title="Adds a status line script to ~/.claude/settings.json that shows the current Tingly Box connection status in the Claude Code prompt." arrow placement="top">
                                        <InfoOutlinedIcon sx={{ fontSize: iconSize.xs, color: 'text.disabled', cursor: 'help' }} />
                                    </Tooltip>
                                </Stack>
                            }
                        />
                    </Box>
                </DialogContent>

                <DialogActions sx={{ px: 3, pb: 2, pt: 1, gap: 1, justifyContent: 'space-between' }}>
                    <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
                        <Button
                            onClick={() => setPreviewOpen(true)}
                            size="small"
                            startIcon={<VisibilityOutlinedIcon />}
                            sx={{ textTransform: 'none', color: 'text.secondary' }}
                        >
                            {modalText.previewButton}
                        </Button>
                        <Button
                            onClick={() => setBackupDialogOpen(true)}
                            size="small"
                            startIcon={<HistoryIcon />}
                            sx={{ textTransform: 'none', color: 'text.secondary' }}
                        >
                            {t('claudeCode.backupRestore.button')}
                        </Button>
                    </Box>
                    <Box sx={{ display: 'flex', gap: 1 }}>
                        <Button onClick={onClose} color="inherit">
                            Close
                        </Button>
                        {canApply && (
                            <Button
                                onClick={() => handleApply(installStatusLine)}
                                variant="contained"
                                disabled={isApplyLoading || isConfigLoading}
                                startIcon={isApplyLoading ? <CircularProgress size={14} color="inherit" /> : null}
                            >
                                {t('claudeCode.quickApply')}
                            </Button>
                        )}
                    </Box>
                </DialogActions>
            </Dialog>
            {/* Preview dialog: shows the exact env block the backend will write */}
            <Dialog
                open={previewOpen}
                onClose={() => setPreviewOpen(false)}
                maxWidth="md"
                fullWidth
                slotProps={{
                    paper: { sx: { borderRadius: radius.card } }
                }}
            >
                <DialogTitle>
                    <Typography variant="subtitle1" sx={{
                        fontWeight: 600
                    }}>{modalText.previewTitle}</Typography>
                </DialogTitle>
                <DialogContent>
                    <CodeBlock
                        code={JSON.stringify({ env: envConfig }, null, 2)}
                        language="json"
                        filename="settings.json env preview"
                        wrap={true}
                        onCopy={(code) => copyToClipboard(code, 'env preview')}
                        maxHeight={480}
                        minHeight={200}
                    />
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setPreviewOpen(false)}>{t('common.close')}</Button>
                </DialogActions>
            </Dialog>
            {/* Backups of ~/.claude/settings.json and ~/.claude.json saved by Quick Apply */}
            <BackupRestoreDialog
                open={backupDialogOpen}
                onClose={() => setBackupDialogOpen(false)}
                configTypes={['claude_settings', 'claude_onboarding']}
                onRestored={() => setConfigReloadKey(k => k + 1)}
            />
        </>
    );
};

export default ClaudeCodeConfigModal;
