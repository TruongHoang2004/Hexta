package events

// Connection platforms. Every connection has exactly one platform; a tenant may hold any number of connections.
const (
	PlatformFacebook = "facebook"
	PlatformTelegram = "telegram"
	// PlatformTestPlatform is a bot platform at a tenant-supplied URL that speaks the Telegram Bot API wire format
	// (the local mock platform behind a tunnel). Servers list and accept it only when TEST_PLATFORM_ENABLED is set.
	PlatformTestPlatform = "testplatform"
)

// Platforms lists the connection platforms events may carry.
var Platforms = map[string]bool{PlatformFacebook: true, PlatformTelegram: true, PlatformTestPlatform: true}
