package rights

// Product access values and the shared RW/RO/NONE/DENY display vocabulary.
// Providers enforce their own filesystem and protocol permissions; this
// package keeps the product words in one place without a second evaluator.

import "naslo/internal/errs"

// RightManageSystem is the single M1 MANAGEMENT right: the right that
// decides who may administer the NAS (the ADMIN product role carries it;
// Normal User does not). It is a different axis from the data rights above
// — 产品管理权限不自动等同文件读写 (architecture.md §6.1). The value string
// is frozen: it is the wire word of DB-side authorization (the control
// plane's principal_roles grants map the ADMIN role onto it), so renaming
// it would silently strip existing administrators.
const RightManageSystem = "system.manage"

// RightManageMedia is the media APP management right (naslo-6xx.11):
// creating/deleting media libraries, changing their configuration and ACL,
// and triggering library scans are media-app management operations and
// require it (architecture.md §6.1: 官方应用的管理权与用户内容权分开授权;
// 登录会话本身不够). It is RightManageSystem's sibling on the same
// app-management axis — one more vocabulary entry, not a second framework —
// and it does NOT imply the user-content axis (browse, play state, personal
// playlists), which is judged by the upstream identity and library ACL.
// The value string is frozen for the same reason as RightManageSystem: it
// is the wire word of DB-side authorization (principal_roles grants), so
// renaming it would silently strip existing holders.
const RightManageMedia = "media.manage"

// RightManagePhotos is the photos APP management right: creating/deleting
// photo libraries, changing their configuration and triggering library scans
// are photos-app management operations and require it (architecture.md §6.1:
// 官方应用的管理权与用户内容权分开授权;登录会话本身不够). It is
// RightManageMedia's sibling on the same app-management axis — the Immich
// product face gets its own word so a future per-app grant can distinguish
// the two apps — and it does NOT imply the user-content axis (timeline,
// albums, uploads, trash), which is judged by the upstream identity and
// library ACL. The value string is frozen for the same reason as its
// siblings: it is the wire word of DB-side authorization (principal_roles
// grants), so renaming it would silently strip existing holders.
const RightManagePhotos = "photos.manage"

// RightUseMedia is the media APP usage right (naslo-uw6y): the per-request
// gate of the media app's API entry (architecture.md §7: nasd 内的应用专用
// API 入口在每次请求中复验当前 NAS 会话、用户状态和应用授权). It is the
// usage-axis sibling of RightManageMedia — entry, not administration: a
// holder may reach the app's read/browse faces with content visibility still
// judged by the upstream identity and library ACL, and it does NOT imply
// RightManageMedia. Current product vocabulary: the holder set is every NAS
// user principal carrying a product role (ADMIN or USER; protocol accounts
// hold no role and are typed-refused). When per-app usage grants ship, only
// the wiring that evaluates this word changes — the gate and the wire word
// stay. The value string is the wire word of DB-side authorization the same
// way its manage siblings are; it is new (no stored grants exist yet), so it
// is frozen from birth by this comment rather than by migration data.
const RightUseMedia = "media.use"

// RightUsePhotos is the photos APP usage right (naslo-uw6y) — RightUseMedia's
// sibling on the usage axis, with its own word so a future per-app grant can
// distinguish the two apps, exactly like the manage pair. Same holder
// vocabulary, same frozen-word rule.
const RightUsePhotos = "photos.use"

// ProductAccess is the stored access value of one product grant row.
type ProductAccess string

const (
	// AccessReadWrite grants the full data-rights set on the entry.
	AccessReadWrite ProductAccess = "RW"
	// AccessReadOnly grants the read-only subset (reads never mutations).
	AccessReadOnly ProductAccess = "RO"
	// AccessDeny is the explicit product deny word.
	AccessDeny ProductAccess = "DENY"
)

// valid reports whether the access value is in the frozen three-value
// vocabulary. The storage layer admits through it before persisting.
func (a ProductAccess) valid() bool {
	switch a {
	case AccessReadWrite, AccessReadOnly, AccessDeny:
		return true
	}
	return false
}

// ValidateProductAccess checks one stored access value against the frozen
// vocabulary; the storage layer calls it at admission so an out-of-vocabulary
// value is refused instead of failing closed somewhere downstream.
func ValidateProductAccess(a string) error {
	if !ProductAccess(a).valid() {
		return errs.E(errs.CodeSchemaInvalid, `product access must be "RW", "RO" or "DENY"`)
	}
	return nil
}

// DisplayPermission is the shared four-state UI vocabulary of architecture.md
// §6.1: RW、RO、未授权(NONE)、显式 Deny(DENY).
type DisplayPermission string

const (
	// DisplayReadWrite: read/write access.
	DisplayReadWrite DisplayPermission = "RW"
	// DisplayReadOnly: read-only access.
	DisplayReadOnly DisplayPermission = "RO"
	// DisplayNone: the subject has no displayed access grant.
	DisplayNone DisplayPermission = "NONE"
	// DisplayDeny: the product explicitly denies access.
	DisplayDeny DisplayPermission = "DENY"
)
