// Package website holds the address of the official website, which is
// compiled into every server.
package website

// Address is the official website, without a slash at the end. The official
// plugin directory is below it (docs/design/plugin-directory.md); a server
// asks for it only after an admin turned it on. With "" servers do not offer it.
//
// It is a variable so that a build can set it:
// -ldflags "-X github.com/WangYihang/Platypus/internal/website.Address=https://..."
var Address = "https://platypus.overflow.host"
