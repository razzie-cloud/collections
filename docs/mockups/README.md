# Collections views preview

Open [Order overview](index.html) or its [dark counterpart](dark/index.html) directly in a browser. The preview loads the component’s local styles, logo, PicoCSS and HTMX. It uses sample records and keeps edits in memory until reload. Use the language and theme controls above the header to keep your place while switching.

| Screen | Try it |
| --- | --- |
| [Overview](index.html#overview) | Open any collection or view, or start a [new view](index.html#new). |
| [Order overview](index.html#orders) | Search the visible columns, filter or sort by a source field, open a row to inspect the records, or download a CSV or JSON sample. |
| [Joins](index.html#orders/joins) | Change the Customers left join to an inner join. Order #1046 has no matching customer, so the preview drops from ten rows to nine. Add Suppliers to match on Products.Supplier ID. |
| [Columns](index.html#orders/columns) | Drag a grip or use the arrow buttons. Change headings, remove columns and add a field from any source. Save to see the new order. |
| [Deletion blocked](index.html#Customers/delete) | Open either listed view to edit it. Remove the Customers join from both views and save each one. Try deleting Customers again. Orders illustrates protection of the primary source. |

The editor previews the first three matching rows and reports the full count. Changing the primary collection resets the draft’s field choices and joins. Removing a join also removes any fields and later joins that depend on it. The fixture supports one equality filter and one sort. Joined records are read-only. Exports are simple samples. No production service, database, schema changes, or persistent deletion checks are involved.

For HTTP review run `go run scripts/serve.go` from the parent checkout and open [the local preview](http://127.0.0.1:8765/collections/docs/mockups/). Simulated saves and deletes fetch a fixed confirmation fragment without sending input. Direct file previews apply the same changes in memory without a request.

## Screenshots

| Screen | Desktop | Mobile |
| --- | --- | --- |
| Joined results | [Light](index-desktop.png) · [Dark](dark/index-desktop.png) | [Light](index-mobile.png) · [Dark](dark/index-mobile.png) |
| Join builder | [Light](joins-desktop.png) · [Dark](dark/joins-desktop.png) | [Light](joins-mobile.png) · [Dark](dark/joins-mobile.png) |
| Column editor | [Light](columns-desktop.png) · [Dark](dark/columns-desktop.png) | [Light](columns-mobile.png) · [Dark](dark/columns-mobile.png) |
| Deletion blocked | [Light](blocked-desktop.png) · [Dark](dark/blocked-desktop.png) | [Light](blocked-mobile.png) · [Dark](dark/blocked-mobile.png) |

Brave checked the sample screens at 320, 390, 768 and 1440 pixels in English and Hungarian in both themes. Representative screenshots were visually inspected. Interaction checks included join results, column movement, headings, validation, source records, theme and language changes, primary and secondary dependencies, and simulated creation and deletion. Direct file opening and a sample save were also checked in both themes. Physical touch devices and other browser engines were outside this review.
