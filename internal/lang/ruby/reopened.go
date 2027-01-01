package ruby

// A class that a program opens again: class ActiveRecord::Base with no superclass, to add methods to it, reads like a new
// class. For the core's classes the core list tells; for a gem's class nothing in the program does, so the classes of
// widely used gems that applications derive from, and so patch, are named here.

// gemClasses are classes of gems that applications derive from.
var gemClasses = map[string]bool{
	// Rails
	"ActionCable::Channel::Base": true, "ActionCable::Connection::Base": true, "ActionController::API": true,
	"ActionController::Base": true, "ActionController::Metal": true, "ActionMailer::Base": true, "ActionView::Base": true,
	"ActiveJob::Base": true, "ActiveRecord::Base": true, "ActiveRecord::Migration": true, "ActiveRecord::Relation": true,
	"ActiveSupport::TestCase": true, "Rails::Application": true, "Rails::Engine": true, "Rails::Railtie": true,
	// Grape, graphql-ruby, Sinatra, Thor
	"Grape::API": true, "Grape::API::Instance": true, "Grape::Entity": true, "GraphQL::Schema": true,
	"GraphQL::Schema::Enum": true, "GraphQL::Schema::InputObject": true, "GraphQL::Schema::Mutation": true,
	"GraphQL::Schema::Object": true, "GraphQL::Schema::RelayClassicMutation": true, "GraphQL::Schema::Resolver": true,
	"GraphQL::Schema::Scalar": true, "GraphQL::Schema::Subscription": true, "GraphQL::Schema::Union": true,
	"Sinatra::Application": true, "Sinatra::Base": true, "Thor": true, "Thor::Group": true,
}

// reopened is the library class that class c of the program, written with no superclass, opens again ("": none known): the
// methods the program does not define on it are the library's.
func (u *unit) reopened(c *ns) string {
	if gemClasses[c.qn] {
		return c.qn
	}
	return u.l.core.consts[c.qn]
}
