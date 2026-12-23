package plugin

// maxKernelBytes is up to where extism's own memory may grow. What a
// plugin and the host hand each other goes through it. It starts at 1 MiB
// and never shrinks, and after calls that hand over thousands of pieces
// each new one costs more, because extism goes through the blocks of the
// earlier calls. Answers of several 100 KB, a page of logins, need 1.7 MB
// and do not slow it down; a new instance for each of them would.
const maxKernelBytes = 2 << 20

// worn says whether a new instance would be faster than this one. One
// that holds a process or connection open is needed for a later call.
func (i *instance) worn() bool {
	return i.plugin != nil && i.plugin.Memory().Size() > maxKernelBytes && !i.pctx.holdsHandles()
}
