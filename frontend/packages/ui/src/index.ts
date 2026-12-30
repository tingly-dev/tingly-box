// Themes and icons have dedicated entries at @tingly/ui/theme and @tingly/ui/icons.

// Layout and navigation
export { PageLayout, PageLoading, type PageLayoutProps, type PageLoadingProps } from './components/layout/PageLayout';
export { default as PageHeader, type PageHeaderProps } from './components/layout/PageHeader';
export { default as PageContainer, type PageContainerProps } from './components/layout/PageContainer';
export { default as PageSection, type PageSectionProps } from './components/layout/PageSection';
export { default as PageToolbar, type PageToolbarProps } from './components/layout/PageToolbar';
export { SidebarGroupHeader, type SidebarGroupHeaderProps } from './components/navigation/SidebarGroupHeader';
export { default as Surface, type SurfaceProps } from './components/layout/Surface';
export { default as EmptyState, type EmptyStateProps } from './components/feedback/EmptyState';
export { default as LoadingState, type LoadingStateProps } from './components/feedback/LoadingState';
export { default as ErrorState, type ErrorStateProps } from './components/feedback/ErrorState';
export { ConfigRow, type ConfigRowProps, type ConfigTab, type TabKey } from './components/layout/ConfigRow';

// Cards and sections
export { UnifiedCard, type UnifiedCardProps, type UnifiedCardGridSpan } from './components/cards/UnifiedCard';
export { CardGrid, CardGridItem, type CardGridProps, type CardGridItemProps } from './components/cards/CardGrid';
export { SectionCard, type SectionCardProps } from './components/cards/SectionCard';
export { CollapsibleCard, type CollapsibleCardProps } from './components/cards/CollapsibleCard';
export { AdvancedSection, type AdvancedSectionProps } from './components/cards/AdvancedSection';

// Inputs and actions
export { ChoiceToggle, type ChoiceOption, type ChoiceToggleProps } from './components/inputs/ChoiceToggle';
export { IconToggleGroup, type IconToggleGroupProps } from './components/inputs/IconToggleGroup';
export { default as TimeRangeControl, TOOLBAR_CONTROL_HEIGHT, type TimeRangeOption, type TimeRangeControlProps } from './components/inputs/TimeRangeControl';
export { CopyIconButton, type CopyIconButtonProps } from './components/inputs/CopyIconButton';
export { MenuChoiceItem, MenuChoiceContent, type MenuChoiceItemProps, type MenuChoiceContentProps } from './components/inputs/MenuChoiceItem';
export { SearchField } from './components/inputs/SearchField';
export { default as SelectWithCustom, type SelectOption, type CustomSpec, type SelectWithCustomProps } from './components/inputs/SelectWithCustom';
export { default as TriStateSwitch, triStateOf, type TriState, type TriStateSwitchProps } from './components/inputs/TriStateSwitch';

// Dialogs and guidance
export { default as DialogHeader, type DialogHeaderProps } from './components/dialogs/DialogHeader';
export { default as ConfirmDialog, type ConfirmDialogProps } from './components/dialogs/ConfirmDialog';
export { default as ConfirmPopover, type ConfirmPopoverProps } from './components/dialogs/ConfirmPopover';
export { default as CustomValueDialog, type CustomValueDialogProps } from './components/dialogs/CustomValueDialog';
export { CoachMark, type CoachMarkProps } from './components/feedback/CoachMark';
export { StepGuide, GuideButton, useStepGuide, type GuideStep } from './components/feedback/StepGuide';

// Labels, status and notifications
export { EntityLabel, type EntityLabelProps } from './components/feedback/EntityLabel';
export { default as StatusDot, type StatusDotProps } from './components/feedback/StatusDot';
export { default as Tag, type TagProps } from './components/feedback/Tag';
export { StatusDots, type StatusDotsProps } from './components/feedback/StatusDots';
export { NotificationProvider } from './components/feedback/NotificationProvider';
export { notify, type NotifyNavigation, type NotifyOptions, type NotifySeverity } from './utils/notify';

// Hooks
export { useRowOverflowMenu } from './hooks/useRowOverflowMenu';
export { useTableSort, type SortOrder } from './hooks/useTableSort';
export { useBackToClose } from './hooks/useBackToClose';
export { useCopyFeedback, type CopyFeedbackState } from './hooks/useCopyFeedback';
export { useInputHistory, mergeHistory, type HistoryItem, type InputHistory, type UseInputHistoryOptions } from './hooks/useInputHistory';
export { useIsPhone } from './hooks/useIsPhone';
export { PhoneShellContext, usePhoneShell } from './hooks/usePhoneShell';
export { useNarrow } from './hooks/useNarrow';

// Utilities
export { writeToClipboard } from './utils/clipboard';
export { useDocumentTitle, composeTitle, truncatePart, type TitlePart } from './utils/documentTitle';
export { formatDurationShort } from './utils/duration';
export {
    entityText, shortId, bareId, aliasOrName,
    type EntityKind, type EntityParts, type ShortId, type EntityTextOptions,
} from './utils/entityLabel';
export type { Translate } from './utils/translate';
