package datastar

// Pins for the local Datastar client and its Go SDK.
const (
	ClientVersion = "v1.0.4"
	// ClientBundleSHA256 is assets/js/datastar.js after the upstream
	// sourceMappingURL line was removed. The upstream file, including that
	// line, hashes to 727844adfc825ee651fb93c544a2a739986f9a21820a94524b35f0cac470cf91.
	ClientBundleSHA256 = "27fb94cd95af4bc2d5039223df237debb8e5828e881e8334903e391851c50d23"
	SDKModule          = "github.com/starfederation/datastar-go"
	SDKVersion         = "v1.2.2"
)
