// Themes and icons have dedicated entries at @tingly/ui/theme and @tingly/ui/icons.

// Layout and navigation
export { PageLayout, PageLoading, type PageLayoutProps, type PageLoadingProps } from './components/PageLayout';
export { default as PageHeader, type PageHeaderProps } from './components/PageHeader';
export { SidebarGroupHeader, type SidebarGroupHeaderProps } from './components/SidebarGroupHeader';
export { default as Surface, type SurfaceProps } from './components/Surface';
export { default as EmptyState, type EmptyStateProps } from './components/EmptyState';

// Inputs and actions
export { CopyIconButton, type CopyIconButtonProps } from './components/CopyIconButton';
export { MenuChoiceItem, MenuChoiceContent, type MenuChoiceItemProps, type MenuChoiceContentProps } from './components/MenuChoiceItem';
export { SearchField } from './components/SearchField';
export { default as SelectWithCustom, type SelectOption, type CustomSpec, type SelectWithCustomProps } from './components/SelectWithCustom';
export { default as TriStateSwitch, triStateOf, type TriState, type TriStateSwitchProps } from './components/TriStateSwitch';

// Dialogs and guidance
export { default as DialogHeader, type DialogHeaderProps } from './components/DialogHeader';
export { default as ConfirmDialog, type ConfirmDialogProps } from './components/ConfirmDialog';
export { default as ConfirmPopover, type ConfirmPopoverProps } from './components/ConfirmPopover';
export { default as CustomValueDialog, type CustomValueDialogProps } from './components/CustomValueDialog';
export { CoachMark, type CoachMarkProps } from './components/CoachMark';
export { StepGuide, GuideButton, useStepGuide, type GuideStep } from './components/StepGuide';

// Labels, status and notifications
export { EntityLabel, type EntityLabelProps } from './components/EntityLabel';
export { default as StatusDot, type StatusDotProps } from './components/StatusDot';
export { StatusDots, type StatusDotsProps } from './components/StatusDots';
export { NotificationProvider } from './components/NotificationProvider';
export { notify, type NotifyNavigation, type NotifyOptions, type NotifySeverity } from './utils/notify';

// Hooks
export { useBackToClose } from './hooks/useBackToClose';
export { useCopyFeedback, type CopyFeedbackState } from './hooks/useCopyFeedback';
export { useInputHistory, mergeHistory, type HistoryItem, type InputHistory, type UseInputHistoryOptions } from './hooks/useInputHistory';
export { useIsPhone } from './hooks/useIsPhone';
export { PhoneShellContext, usePhoneShell } from './hooks/usePhoneShell';

// Utilities
export { writeToClipboard } from './utils/clipboard';
export { useDocumentTitle, composeTitle, truncatePart, type TitlePart } from './utils/documentTitle';
export { formatDurationShort } from './utils/duration';
export {
    entityText, shortId, bareId, aliasOrName,
    type EntityKind, type EntityParts, type ShortId, type EntityTextOptions,
} from './utils/entityLabel';
export type { Translate } from './utils/translate';
