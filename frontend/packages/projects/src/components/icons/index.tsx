/**
 * Tingly Box's icon set (@tingly/ui/icons), plus the few Projects needs that
 * Tingly Box does not have. Import icons from here; for anything else use
 * `tablerMui(IconFoo)` and add it here if it is worth reusing. Do not import
 * `@mui/icons-material` directly.
 */
import {
    IconArchiveOff,
    IconBook,
    IconBookmark,
    IconFileOff,
    IconFiles,
    IconArrowUp,
    IconArrowLeft,
    IconChevronRight,
    IconBellOff,
    IconArrowsMoveVertical,
    IconFold,
    IconCircleDashed,
    IconCircleDashedCheck,
    IconCircleDot,
    IconCommand,
    IconFileArrowRight,
    IconFileDiff,
    IconFileMinus,
    IconFilePencil,
    IconFilePlus,
    IconFileUpload,
    IconFolder,
    IconFolderOff,
    IconFolderOpen,
    IconFileUnknown,
    IconFolderPlus,
    IconFolderShare,
    IconGitBranch,
    IconGitCommit,
    IconGitMerge,
    IconGitPullRequest,
    IconHandStop,
    IconHistoryToggle,
    IconCopyCheck,
	IconLayoutKanban,
    IconLayoutRows,
    IconLayoutSidebarLeftCollapse,
    IconLayoutSidebarLeftExpand,
    IconLayoutSidebarRight,
    IconLayoutSidebarRightCollapse,
    IconLayoutSidebarRightExpand,
    IconListTree,
    IconLoader2,
    IconMessage,
    IconMessageCircleQuestion,
    IconMessages,
    IconMinus,
    IconLayout2,
    IconPaperclip,
    IconPencil,
    IconPlus,
    IconPictureInPictureOff,
    IconPictureInPictureOn,
    IconRefresh,
    IconPlayerStopFilled,
    IconStack2,
    IconStarFilled,
    IconTextPlus,
} from '@tabler/icons-react';
import { tablerMui, tablerMuiFilled } from '@tingly/ui/icons';

export * from '@tingly/ui/icons';

// A starred item shows the filled star; Tingly Box's Star is the outline.
export const Book = tablerMui(IconBook);
export const Bookmark = tablerMui(IconBookmark);
export const Star = tablerMuiFilled(IconStarFilled);

export const Stack = tablerMui(IconStack2);
export const ExpandAll = tablerMui(IconArrowsMoveVertical);
export const CollapseAll = tablerMui(IconFold);
export const BellOff = tablerMui(IconBellOff);
export const Unarchive = tablerMui(IconArchiveOff);
export const Folder = tablerMui(IconFolder);
export const DriveFileMove = tablerMui(IconFolderShare);
export const FolderOff = tablerMui(IconFolderOff);
export const FolderOpen = tablerMui(IconFolderOpen);
export const FileUnknown = tablerMui(IconFileUnknown);
export const ChatBubble = tablerMui(IconMessage);
export const Forum = tablerMui(IconMessages);
export const ArrowUpward = tablerMui(IconArrowUp);
export const ArrowBack = tablerMui(IconArrowLeft);
export const ChevronRight = tablerMui(IconChevronRight);
export const Stop = tablerMuiFilled(IconPlayerStopFilled);
export const UploadFile = tablerMui(IconFileUpload);
export const PostAdd = tablerMui(IconTextPlus);
export const SidebarCollapse = tablerMui(IconLayoutSidebarLeftCollapse);
export const SidebarExpand = tablerMui(IconLayoutSidebarLeftExpand);
// Two projects one above the other (the split view's drop zones).
export const SplitRows = tablerMui(IconLayoutRows);
export const Pencil = tablerMui(IconPencil);
export const Attach = tablerMui(IconPaperclip);
export const Add = tablerMui(IconPlus);
export const Command = tablerMui(IconCommand);
export const MemoryOff = tablerMui(IconHistoryToggle);
export const Branch = tablerMui(IconGitBranch);
export const Merge = tablerMui(IconGitMerge);
export const GitCommit = tablerMui(IconGitCommit);
export const PullRequest = tablerMui(IconGitPullRequest);
export const IssueOpened = tablerMui(IconCircleDot);
export const OverviewPane = tablerMui(IconLayoutSidebarRight);
export const RailHide = tablerMui(IconLayoutSidebarRightCollapse);
export const RailShow = tablerMui(IconLayoutSidebarRightExpand);
export const Question = tablerMui(IconMessageCircleQuestion);
export const DiffIcon = tablerMui(IconFileDiff);
export const Spinner = tablerMui(IconLoader2);
export const Refresh = tablerMui(IconRefresh);
export const HandStop = tablerMui(IconHandStop);
export const NewFolder = tablerMui(IconFolderPlus);
export const CircleDashed = tablerMui(IconCircleDashed);
/** Mark a thread resolved: the header's one-click button. */
export const ResolveThread = tablerMui(IconCircleDashedCheck);
export const DockMain = tablerMui(IconPictureInPictureOff);
export const FloatWindow = tablerMui(IconPictureInPictureOn);
export const Minimize = tablerMui(IconMinus);
export const LayoutIcon = tablerMui(IconLayout2);
export const Kanban = tablerMui(IconLayoutKanban);
export const MultiSelect = tablerMui(IconCopyCheck);

// The tree view of a change, and a changed file by how it changed.
export const ViewTree = tablerMui(IconListTree);
export const FileAdded = tablerMui(IconFilePlus);
export const FileModified = tablerMui(IconFilePencil);
export const FileDeleted = tablerMui(IconFileMinus);
export const FileRenamed = tablerMui(IconFileArrowRight);
/** The files threads sent (send_file): the project's and a thread's Files lists. */
export const SentFiles = tablerMui(IconFiles);
/** A sent file no longer in the library. */
export const FileMissing = tablerMui(IconFileOff);
