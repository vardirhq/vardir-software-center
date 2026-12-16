package release

// PublicKeys verify Software Center updates. Generate the key pair with
// `go run ./tools/release keygen`, which rewrites this file. Keep an old key
// listed until every supported version trusts its replacement.
var PublicKeys = []string{}
