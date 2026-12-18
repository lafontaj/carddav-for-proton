// Package core maps Proton contacts to vCard cards and back.
//
// The package knows nothing about CardDAV, the desktop or translations.
// It returns data and error codes, never sentences meant for a human:
// wording belongs to the layer that talks to the user. This keeps the
// package reusable as is, for instance from an Android build.
package core
