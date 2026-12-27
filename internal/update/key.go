package update

// Key is the public half of the key that signs releases, in base64. The
// private half is a secret of the release workflow. While this is empty,
// GeekTerm does not look for updates. docs/RELEASING.md tells how it is made.
var Key = "9JyZfr6MEiUeessQOjQG+ucU506RcktLmiMbh/7oYmg="

// Base is where the releases are.
var Base = "https://github.com/patricklind/GeekTerm/releases"
