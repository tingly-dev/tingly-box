// Package toolconfig builds, applies, compares and restores external tool
// configuration. HTTP and CLI callers supply the local gateway URL for writes.
// Manual previews may target a different address. Claude launches resolve
// settings from the same rules and preferences, keeping generated profile
// artifacts separate from the user's main settings.
package toolconfig
