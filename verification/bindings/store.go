package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

const whichRows = "which rows these are, and what the database itself changes because of it"

var storeModes = of(StoreModes,
	Binding{Entry: "Read", Means: "The statement reads rows of the table and changes none of them.", Acts: model.Read},
	Binding{Entry: "Insert", Means: "If the statement does not fail, the table then has new rows; those it had are as before, but for the columns that are written where the row exists.", Unsaid: "what the database itself changes because of it", Form: model.Places, Acts: model.Write},
	Binding{Entry: "Update", Means: "If the statement does not fail, rows of the table then have other values; it has as many rows as before.", Unsaid: whichRows, Form: model.AValue, Acts: model.Write},
	Binding{Entry: "Delete", Means: "If the statement does not fail, rows of the table are then gone.", Unsaid: whichRows, Form: model.AValue, Acts: model.Write},
)

var storeRoles = of(StoreRoles,
	Binding{Entry: "Selected", Means: "The value of this column is part of the result."},
	Binding{Entry: "Key", Means: "Only rows are used whose value in this column stands to the value that is passed as the statement says."},
	Binding{Entry: "Filter", Means: "Whether a row is used depends on its value in this column.", Unsaid: "on which condition", Form: model.AValue},
	Binding{Entry: "Order", Means: "The rows of the result come in the order of this column."},
	Binding{Entry: "Written", Means: "If the statement does not fail, this column then has the value that is passed, in the rows it writes."},
	Binding{Entry: "Upsert", Means: "Where the row exists already, this column of it has the new value, if the statement does not fail."},
	Binding{Entry: "ReadFor", Means: "The value of this column is used to compute one that is written or given back.", Unsaid: "how it is computed", Form: model.AValue},
)
