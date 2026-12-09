// The page primitives. The theme lives at '@tingly/ui/theme' (plus
// '@tingly/ui/theme/<file>' for fonts, status, elevation, controls, options)
// and the icons at '@tingly/ui/icons'.
export { default as PageLayout } from './components/PageLayout';
export { default as PageHeader } from './components/PageHeader';
export { default as Surface } from './components/Surface';
export { default as StatusDot } from './components/StatusDot';
export { default as TriStateSwitch, triStateOf } from './components/TriStateSwitch';
export type { TriState } from './components/TriStateSwitch';
export { default as EmptyState } from './components/EmptyState';
export { default as DialogHeader } from './components/DialogHeader';
export { default as ConfirmDialog } from './components/ConfirmDialog';
export { default as ConfirmPopover } from './components/ConfirmPopover';
export type { ConfirmPopoverProps } from './components/ConfirmPopover';
export { CoachMark } from './components/CoachMark';
export { StepGuide, GuideButton, useStepGuide } from './components/StepGuide';
export type { GuideStep } from './components/StepGuide';
export { CopyIconButton } from './components/CopyIconButton';
export { useCopyFeedback } from './hooks/useCopyFeedback';
export { useInputHistory, mergeHistory } from './hooks/useInputHistory';
export type { HistoryItem, InputHistory, UseInputHistoryOptions } from './hooks/useInputHistory';
export { writeToClipboard } from './utils/clipboard';
export { EntityLabel } from './components/EntityLabel';
export type { EntityLabelProps } from './components/EntityLabel';
export { entityText, shortId, bareId, aliasOrName } from './utils/entityLabel';
export type { EntityKind, EntityParts, ShortId, EntityTextOptions } from './utils/entityLabel';
export { default as SelectWithCustom } from './components/SelectWithCustom';
export type { SelectOption, CustomSpec, SelectWithCustomProps } from './components/SelectWithCustom';
export { default as MenuChoiceItem, MenuChoiceContent } from './components/MenuChoiceItem';
export type { MenuChoiceItemProps, MenuChoiceContentProps } from './components/MenuChoiceItem';
export { default as CustomValueDialog } from './components/CustomValueDialog';
export type { CustomValueDialogProps } from './components/CustomValueDialog';
export { formatDurationShort } from './utils/duration';
export { useDocumentTitle, composeTitle, truncatePart } from './utils/documentTitle';
export type { TitlePart } from './utils/documentTitle';
