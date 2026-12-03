module procoder

go 1.27

// A bare `go 1.27` is a floor, not a version: setup-go reads go.mod and
// installs whatever the newest 1.27.x is on the day the job runs, so the
// same commit builds with different compilers weeks apart. Patch releases
// change codegen and vet, and Go stamps the toolchain into the binary, so
// a rebuilt dist/ binary stops matching the committed one for no reason
// the source can explain. Bumping this is a commit, not a Tuesday.
//
// It names the compiler CI builds every released binary with
// (scripts/build-dist.sh, from the tag), so the toolchain stamped into
// what people download is one commit's decision. The `go` line above is
// the lowest version procoder's one dependency allows (kuvryn-orbit-go
// declares 1.27) — this pins the compiler, not the language the code may
// use, and keeping the bar low for who can build procoder costs nothing.
toolchain go1.27.2

require github.com/azrtydxb/kuvryn-orbit-go v0.2.0

// debt: the Orbit client is the tree Orbit's tools/publishclient generates,
// kept in third_party/ because kuvryn-orbit-go has never been published
// (ceiling: an unpublished, hand-copied client that no tag pins). Revisit
// when Orbit #508 publishes a tag: go get it, drop this replace and delete
// third_party/ before the orbit-backend pull request merges.
replace github.com/azrtydxb/kuvryn-orbit-go => ./third_party/kuvryn-orbit-go
