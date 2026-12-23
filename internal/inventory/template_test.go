package inventory_test

// Its template makes storage.Open fast in the tests of this package, which
// cannot import it themselves: it imports this package.
import _ "github.com/WangYihang/Platypus/internal/storage/storagetest"
