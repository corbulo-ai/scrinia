# Writes core.txt: the core of the pinned Ruby with no gem and no library required (ruby --disable-gems): its
# top-level classes and modules (const, with the name of the class an alias names: Mutex is Thread::Mutex), the
# methods every object answers through Object, Kernel and BasicObject, with the module defining each (object:
# private ones included, which are called with no receiver), and those nil answers (nil), and the top-level constants
# holding other objects, with their class (value: ENV, ARGV). Run: ruby --disable-gems core.rb > core.txt (TestCoreList checks it).
puts "# Ruby #{RUBY_VERSION}'s core, written by core.rb"
Object.constants.sort.each do |c|
  v = Object.const_get(c)
  next puts("value #{c} #{v.class}") unless v.is_a?(Module)
  next unless v.name
  puts v.name == c.to_s ? "const #{c}" : "const #{c} #{v.name}"
end
(Object.instance_methods + Object.private_instance_methods + BasicObject.private_instance_methods).uniq.sort.each do |m|
  puts "object #{m} #{Object.instance_method(m).owner}"
end
NilClass.instance_methods.sort.each { |m| puts "nil #{m}" }
