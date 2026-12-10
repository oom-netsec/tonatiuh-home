package inventory

import "tonatiuh/backend/internal/texts/catalog"

func init() { catalog.Watch() } // every text a test builds is in the catalog and matches its types
