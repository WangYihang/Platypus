// Package website holds the address of the official website, which is
// compiled into every server.
package website

// Address is the official website, such as "https://example.org", without a
// slash at the end. What servers ask it for is on paths below it: the usage
// statistics (docs/design/usage-statistics.md). Empty until the website has a
// domain of its own, and then servers do not offer what needs it.
//
// It is a variable so that a build can set it:
// -ldflags "-X github.com/WangYihang/Platypus/internal/website.Address=https://..."
var Address = ""
