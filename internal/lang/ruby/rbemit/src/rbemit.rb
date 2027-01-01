# rbemit is the code index's Ruby emitter. It parses a batch of files with Prism, Ruby's own parser, and writes each
# file's tree as one JSON document on its own line, in the order the files were given. It never requires, loads or
# evaluates a file it reads. Every node is written with its type, its byte range, its set flags and its fields
# (Prism::Reflection's); a local variable node carries the depth Prism resolved it at (which enclosing scope owns it).
# What a node type means is the Go side's table (lang/ruby).
# Run: ruby --disable-gems -W0 -e <this script> <root> <node types>   (the files on stdin, one checkout-relative path a
#      line; node types: the construct table's, comma-joined)
require "prism"
require "json"

root = ARGV.fetch(0)
known = ARGV.fetch(1).split(",").to_h { |t| [t, true] }

# A field Prism holds as a location only (the place of a keyword, an operator) is not written: the node's range and
# its children carry what the index reads.
FIELDS = Hash.new do |h, klass|
  h[klass] = Prism::Reflection.fields_for(klass).filter_map do |f|
    case f
    when Prism::Reflection::LocationField, Prism::Reflection::OptionalLocationField then nil
    else [f.name, f.class, f.respond_to?(:flags) ? f.flags : nil]
    end
  end
end

INT64 = (-(2**63))..(2**63 - 1)

class Unknown < StandardError; end

def text(s)
  # a string's bytes as written; not valid UTF-8: its UTF-8 reading with each invalid byte replaced, marked lossy
  u = s.dup.force_encoding(Encoding::UTF_8)
  u.valid_encoding? ? [u, false] : [u.scrub("�"), true]
end

def node(n, known)
  type = n.class.name.delete_prefix("Prism::")
  raise Unknown, type unless known[type]
  out = { "t" => type, "s" => n.location.start_offset, "e" => n.location.end_offset }
  FIELDS[n.class].each do |name, kind, flags|
    if kind == Prism::Reflection::FlagsField # read by its predicates: the flags word itself is not public
      set = flags.select { |f| n.public_send(f) }.map { |f| f.to_s.delete_suffix("?") }
      out["f"] = set unless set.empty?
      next
    end
    v = n.public_send(name)
    case kind.name.delete_prefix("Prism::Reflection::")
    when "NodeField", "OptionalNodeField"
      out[name.to_s] = v && node(v, known)
    when "NodeListField"
      out[name.to_s] = v.map { |c| node(c, known) }
    when "ConstantField", "OptionalConstantField"
      out[name.to_s] = v&.to_s
    when "ConstantListField"
      out[name.to_s] = v.map(&:to_s)
    when "StringField"
      s, lossy = text(v)
      out[name.to_s] = s
      out["lossy"] = true if lossy
    when "IntegerField"
      out[name.to_s] = INT64.cover?(v) ? v : v.to_s
    when "FloatField"
      out[name.to_s] = v.finite? ? v : v.to_s
    else
      raise "rbemit: field #{name} of #{type} is of a kind the emitter does not write: #{kind}"
    end
  end
  out
end

$stdout.binmode
$stdin.each_line("\0", chomp: true) do |path|
  break if path.empty?
  doc = { "path" => path }
  begin
    r = Prism.parse_file(File.join(root, path))
    if r.errors.empty?
      doc["tree"] = node(r.value, known)
      doc["comments"] = r.comments.map { |c| [c.location.start_offset, c.location.end_offset] }
      doc["end"] = r.data_loc&.start_offset # __END__: what follows is data, no code
    else
      doc["errors"] = r.errors.map { |e| { "message" => e.message, "at" => e.location.start_offset } }
    end
  rescue Unknown => e
    doc = { "path" => path, "unknown" => e.message }
  rescue SystemCallError, IOError => e
    doc = { "path" => path, "unread" => e.message }
  rescue StandardError, SystemStackError => e
    # the emitter failed on this file: its document names the failure, and the batch's other files are still written
    doc = { "path" => path, "crash" => "#{e.class}: #{e.message} at #{e.backtrace&.first(4)&.join(" ")}" }
  end
  $stdout.write(JSON.generate(doc), "\n")
end
$stdout.flush
