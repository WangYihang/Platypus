package plugin

// maxKernelBytes is up to where extism's own memory may grow, through which a
// plugin and the host hand each other data. It never shrinks, and after calls
// with thousands of pieces each new one costs more, as extism goes through the
// old blocks. Large answers need 1.7 MB and do not slow it down; a new
// instance after each of them would.
const maxKernelBytes = 2 << 20

// worn says whether a new instance would be faster than this one. One
// that holds a process or connection open is needed for a later call.
func (i *instance) worn() bool {
	return i.plugin != nil && i.plugin.Memory().Size() > maxKernelBytes && !i.pctx.holdsHandles()
}
