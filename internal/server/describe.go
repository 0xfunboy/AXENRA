package server

import "axenra.local/app/internal/approval"

// BuiltinCatalog describes local tools without opening a browser, reading user
// configuration, or starting an external runtime. A fresh schema is returned.
func BuiltinCatalog() []approval.Tool { return builtins() }
