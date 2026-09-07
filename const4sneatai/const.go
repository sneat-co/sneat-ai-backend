// Package const4sneatai holds identifiers shared by every Sneat.ai backend package.
package const4sneatai

import "github.com/sneat-co/sneat-go-core/coretypes"

// ExtensionID is the Sneat extension ID of the Sneat.ai Action Protocol.
const ExtensionID coretypes.ExtID = "sneatai"

// ActionsCollection is the space-module collection that stores act_* records.
const ActionsCollection = "actions"

// ActionIDPrefix prefixes every action identifier: act_7f3k9m2x.
const ActionIDPrefix = "act_"

// ConversationsCollection is the space-module collection that stores chat
// conversation records.
const ConversationsCollection = "conversations"

// ConversationIDPrefix prefixes every generated conversation identifier:
// conv_7f3k9m2x.
const ConversationIDPrefix = "conv_"
