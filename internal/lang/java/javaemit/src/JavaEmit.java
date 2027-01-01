// JavaEmit is the code index's Java emitter. It runs javac over a batch of a unit's files in one process (parse,
// enter, attribute, flow: never code generation, never an annotation processor) and writes each file's attributed
// tree as one JSON document per line, in the order the files were given: every node with its kind, byte range,
// attributed type and the declaration it names, and every declaration with its modifiers, members and signature.
// What a kind means is the Go side's table (lang/java). It never runs, loads or generates code of the files it reads.
//
// Run: java -Xmx<heap> --add-exports … -cp <dir> JavaEmit <root> <release> <classes>
//   on stdin, checkout-relative paths, each ended by a zero byte, each section by an empty one: the batch's files, the
//   program's other files (read for their declarations, not written), the source path's
//   directories, the class path's files, and the classes that several programs declare; <classes> the construct table's tree kinds (a file holding any other kind fails, named).
// Exit status: 0 when every file was written (a file javac rejected is written with its errors), 1 on the emitter's
// own failure (a check, an exception of javac's or of the writer).

import com.sun.source.tree.*;
import com.sun.source.util.JavacTask;
import com.sun.tools.javac.code.*;
import com.sun.tools.javac.code.Symbol.*;
import com.sun.tools.javac.code.Type.*;
import com.sun.tools.javac.tree.*;
import com.sun.tools.javac.tree.JCTree.*;
import com.sun.tools.javac.util.Context;
import com.sun.tools.javac.util.Log;

import javax.lang.model.element.Element;
import javax.lang.model.element.ElementKind;
import javax.lang.model.element.Modifier;
import javax.lang.model.type.TypeKind;
import javax.tools.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;

public final class JavaEmit {
    public static void main(String[] args) throws Exception {
        if (args.length != 3) {
            fail("usage: JavaEmit <root> <release> <classes>");
        }
        Path root = Paths.get(args[0]);
        String release = args[1];
        Set<String> known = new HashSet<>(Arrays.asList(args[2].split(",")));
        List<String> paths = new ArrayList<>();
        List<String> context = new ArrayList<>();
        List<Path> sp = new ArrayList<>();
        List<Path> cp = new ArrayList<>();
        Map<String, String> declared = new HashMap<>();
        try (BufferedReader in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8))) {
            for (String l; (l = next(in)) != null && !l.isEmpty(); ) paths.add(l);
            for (String l; (l = next(in)) != null && !l.isEmpty(); ) context.add(l);
            for (String l; (l = next(in)) != null && !l.isEmpty(); ) sp.add(root.resolve(l));
            for (String l; (l = next(in)) != null && !l.isEmpty(); ) cp.add(Paths.get(l));
            for (String l; (l = next(in)) != null; ) {
                int tab = l.indexOf('\t');
                if (tab < 0) fail("a declared class line without its place: " + l);
                declared.put(l.substring(0, tab), l.substring(tab + 1));
            }
        }
        JavaEmit.declared = declared;
        new JavaEmit(root, release, sp, cp, known).run(paths, context);
    }

    /** The next text of in, which a zero byte ends: a file's name may hold any other character. Null where there is none. */
    static String next(Reader in) throws IOException {
        StringBuilder b = new StringBuilder();
        for (int c; (c = in.read()) >= 0; b.append((char) c)) {
            if (c == 0) return b.toString();
        }
        return null;
    }

    /** The document of a file the writer failed on: the failure and the frames it was thrown from. */
    static String crash(String path, Throwable e) {
        StringBuilder b = new StringBuilder(e.toString());
        StackTraceElement[] st = e.getStackTrace();
        for (int i = 0; i < Math.min(st.length, 8); i++) b.append(" at ").append(st[i]);
        Json j = new Json();
        j.obj();
        j.key("path").str(path);
        j.key("emitter").str("javaemit 1");
        j.key("crash").str(b.toString());
        j.end();
        return j.toString();
    }

    static void fail(String msg) {
        System.err.println("javaemit: " + msg);
        System.exit(1);
    }

    /** Of each top-level class another program of the unit also declares, where this program's copy is. */
    static Map<String, String> declared = Map.of();

    /** The binary name a class is written with: javac's, with its top-level class's place when that is declared. */
    static String bin(ClassSymbol c) {
        String flat = c.flatname.toString();
        if (declared.isEmpty()) return flat;
        String at = declared.get(topLevel(c).flatname.toString());
        return at == null ? flat : flat + "@" + at;
    }

    /**
     * The top-level class c is in, itself when it is one: javac's outermostClass casts whatever is below the package,
     * which for an erroneous class is no class.
     */
    static ClassSymbol topLevel(ClassSymbol c) {
        ClassSymbol top = c;
        for (Symbol s = c; s != null && s.kind != Kinds.Kind.PCK; s = s.owner) {
            if (s instanceof ClassSymbol cs) top = cs;
        }
        return top;
    }

    /** How many trees were read through for the declarations in them (FileWriter.declaration). */
    static int scans;

    private final Path root;
    private final String release;
    private final List<Path> sourcepath;
    private final List<Path> classpath;
    private final Set<String> known;

    JavaEmit(Path root, String release, List<Path> sourcepath, List<Path> classpath, Set<String> known) {
        this.root = root;
        this.release = release;
        this.sourcepath = sourcepath;
        this.classpath = classpath;
        this.known = known;
    }

    /** A diagnostic of a file: where, javac's code, and whether the parser reported it. */
    record Diag(long pos, String code, String msg, boolean syntax) {}

    /**
     * Writes the documents of paths. The program's other files (context) are compiled with them, so every class the
     * program declares is found whichever batch holds its file (a second top-level class of a file, a file outside
     * its package's directory, which the source path cannot find by name); only the batch's own classes are
     * attributed and written, and what javac reads of the others for them is their declarations, so a document is the
     * same whatever batch its file is in.
     */
    void run(List<String> paths, List<String> context) throws IOException {
        JavaCompiler javac = ToolProvider.getSystemJavaCompiler();
        Map<JavaFileObject, List<Diag>> diags = new IdentityHashMap<>();
        boolean[] parsing = {true};
        DiagnosticListener<JavaFileObject> dl = d -> {
            if (d.getKind() != Diagnostic.Kind.ERROR || d.getSource() == null) return;
            diags.computeIfAbsent(d.getSource(), k -> new ArrayList<>())
                .add(new Diag(d.getPosition(), d.getCode(), d.getMessage(Locale.ROOT), parsing[0]));
        };
        StandardJavaFileManager fm = javac.getStandardFileManager(dl, Locale.ROOT, StandardCharsets.UTF_8);
        List<File> files = new ArrayList<>();
        for (String p : paths) files.add(root.resolve(p).toFile());
        List<File> all = new ArrayList<>(files);
        for (String p : context) all.add(root.resolve(p).toFile());
        // the release is the JDK's own, so its preview syntax can be read: unnamed variables and patterns are final in
        // the next releases, and without the option a file using one is rejected whole
        List<String> opts = new ArrayList<>(List.of(
            "-proc:none", "-implicit:none", "-Xlint:none", "-nowarn", "-encoding", "UTF-8",
            "--enable-preview", "--release", release, "-XDshould-stop.ifError=FLOW", "-XDshould-stop.ifNoError=FLOW", "-Xmaxerrs",
            "100000"));
        // A source path, empty or not: a name no file of the program declares resolves against no other file (javac would
        // otherwise read the class path). It is given as paths: in an option, a directory with a ":" in its name is two.
        // The class path holds class files alone (libfetch keeps nothing else of a jar), or nothing: the option's "" is the
        // working directory. javac starts the plugins that META-INF/services of a processor path names by itself, and takes the
        // class path for one that is not set: it is set, and empty.
        fm.setLocationFromPaths(StandardLocation.SOURCE_PATH, sourcepath);
        fm.setLocationFromPaths(StandardLocation.CLASS_PATH, classpath);
        fm.setLocationFromPaths(StandardLocation.ANNOTATION_PROCESSOR_PATH, List.of());
        JavacTask task = (JavacTask) javac.getTask(null, fm, dl, opts, null, fm.getJavaFileObjectsFromFiles(all));
        List<CompilationUnitTree> units = new ArrayList<>();
        Set<String> batchPaths = new HashSet<>();
        for (File f : files) batchPaths.add(f.toURI().getPath());
        // A module declaration is written and not compiled: with one, javac takes every file, of other modules of the program too, for
        // that module's, which sees no class path and no package it does not require.
        Map<JCCompilationUnit, com.sun.tools.javac.util.List<JCTree>> modules = new IdentityHashMap<>();
        for (CompilationUnitTree u : task.parse()) {
            JCCompilationUnit cu = (JCCompilationUnit) u;
            if (cu.getModuleDecl() != null) {
                modules.put(cu, cu.defs);
                cu.defs = com.sun.tools.javac.util.List.nil();
            }
            if (batchPaths.contains(u.getSourceFile().toUri().getPath())) units.add(u);
        }
        parsing[0] = false;
        com.sun.tools.javac.api.JavacTaskImpl impl = (com.sun.tools.javac.api.JavacTaskImpl) task;
        impl.enter();
        // the batch's own classes and packages (package-info): what is attributed
        List<Element> own = new ArrayList<>();
        for (CompilationUnitTree u : units) {
            JCCompilationUnit cu = (JCCompilationUnit) u;
            if (cu.getPackage() != null && cu.packge != null && u.getSourceFile().isNameCompatible("package-info", JavaFileObject.Kind.SOURCE)) {
                own.add(cu.packge);
            }
            for (JCTree t : cu.getTypeDecls()) {
                if (t instanceof JCClassDecl cd && cd.sym != null) own.add(cd.sym);
            }
        }
        impl.analyze(own);
        modules.forEach((cu, defs) -> cu.defs = defs);
        Context ctx = ((com.sun.tools.javac.api.BasicJavacTask) task).getContext();
        Symtab syms = Symtab.instance(ctx);
        Types types = Types.instance(ctx);
        com.sun.tools.javac.api.JavacTrees trees = com.sun.tools.javac.api.JavacTrees.instance(ctx);
        com.sun.tools.javac.comp.Enter enter = com.sun.tools.javac.comp.Enter.instance(ctx);
        Map<String, CompilationUnitTree> byPath = new HashMap<>();
        for (CompilationUnitTree u : units) byPath.put(u.getSourceFile().toUri().getPath(), u);
        PrintStream out = new PrintStream(new BufferedOutputStream(new FileOutputStream(FileDescriptor.out), 1 << 16),
            false, StandardCharsets.UTF_8);
        for (int i = 0; i < paths.size(); i++) {
            CompilationUnitTree u = byPath.get(files.get(i).toURI().getPath());
            if (u == null) fail("javac returned no tree for " + paths.get(i));
            List<Diag> ds = diags.getOrDefault(u.getSourceFile(), List.of());
            String doc;
            try {
                doc = new FileWriter(paths.get(i), (JCCompilationUnit) u, ds, types, syms, trees, enter, known).write();
            } catch (RuntimeException | StackOverflowError e) {
                // the writer failed on this file's tree: its document names the failure, and the batch's other files
                // are still written
                doc = crash(paths.get(i), e);
            }
            out.print(doc);
            out.print('\n');
        }
        out.flush();
        if (out.checkError()) fail("writing the output");
    }

    /** One file's document. */
    static final class FileWriter {
        final String path;
        final JCCompilationUnit cu;
        final List<Diag> diags;
        final Types types;
        final Symtab syms;
        final com.sun.tools.javac.api.JavacTrees trees;
        final com.sun.tools.javac.comp.Enter enter;
        final Set<String> known;
        final Bytes bytes;
        final Json j = new Json();
        // the file's types and references, each written once and named by its index
        final Map<String, Integer> typeIdx = new HashMap<>();
        final Json typeTab = new Json();
        int typeN;
        final Map<Symbol, Integer> refIdx = new IdentityHashMap<>();
        final Map<MethodSymbol, String> slots = new IdentityHashMap<>(); // slots(m), by method
        final Json refTab = new Json();
        int refN;
        // every local variable of the file (parameters, locals, pattern bindings, catch and resource variables, lambda
        // parameters) by a number of the file's own
        final Map<Symbol, Integer> locals = new IdentityHashMap<>();
        String unknownKind;
        ClassSymbol in; // the class whose members are being written; null where javac made no symbol of it
        // the declarations looked up for the types they are written with: each member's by its class, and the file's
        // local variables', each read once
        final Map<ClassSymbol, Map<Symbol, JCTree>> memberDecls = new IdentityHashMap<>();
        Map<Symbol, JCTree> localDecls;

        FileWriter(String path, JCCompilationUnit cu, List<Diag> diags, Types types, Symtab syms,
            com.sun.tools.javac.api.JavacTrees trees, com.sun.tools.javac.comp.Enter enter, Set<String> known)
            throws IOException {
            this.path = path;
            this.cu = cu;
            this.diags = diags;
            this.types = types;
            this.syms = syms;
            this.trees = trees;
            this.enter = enter;
            this.known = known;
            this.bytes = new Bytes(cu.getSourceFile().getCharContent(true));
        }

        String write() {
            Json body = new Json();
            body.obj();
            body.key("pkg").str(cu.getPackageName() == null ? "" : cu.getPackageName().toString());
            if (cu.getModule() != null) body.key("module").str(cu.getModule().getName().toString());
            body.key("imports").arr();
            for (JCTree t : cu.getImports()) {
                JCImport im = (JCImport) t;
                body.obj();
                site(body, im);
                body.key("static").bool(im.isStatic());
                body.key("name").str(im.getQualifiedIdentifier().toString());
                Symbol s = TreeInfo.symbol(im.getQualifiedIdentifier());
                if (s != null && s.kind != Kinds.Kind.ERR && s.type != null && !s.type.isErroneous()) {
                    body.key("ref").num(ref(s));
                }
                body.end();
            }
            body.end();
            body.key("classes").arr();
            for (JCTree t : cu.getTypeDecls()) {
                if (t instanceof JCClassDecl c) cls(body, c);
            }
            body.end();
            body.key("errors").arr();
            for (Diag d : diags) {
                body.obj();
                body.key("s").num(d.pos() < 0 ? 0 : bytes.at((int) d.pos()));
                body.key("code").str(d.code());
                body.key("msg").str(d.msg());
                body.key("syntax").bool(d.syntax());
                body.end();
            }
            body.end();
            if (unknownKind != null) body.key("unknown").str(unknownKind);
            body.end();
            j.obj();
            j.key("path").str(path);
            j.key("emitter").str("javaemit 1");
            // the parser rejected the file: written before the tables, so a reader tells it from the document's head
            if (diags.stream().anyMatch(Diag::syntax)) j.key("rejected").bool(true);
            j.key("types").raw(typeTab.done("[", "]"));
            j.key("refs").raw(refTab.done("[", "]"));
            j.key("file").raw(body.close());
            j.end();
            return j.toString();
        }

        // ---- sites

        void site(Json o, JCTree t) {
            int s = TreeInfo.getStartPos(t), e = TreeInfo.getEndPos(t, cu.endPositions);
            if (s < 0) s = t.pos;
            if (e < s) e = s;
            o.key("s").num(bytes.at(s));
            o.key("e").num(bytes.at(e));
        }

        // ---- declarations

        void mods(Json o, JCModifiers m, Symbol s) {
            long f = s != null ? s.flags() : m.flags;
            o.key("mods").arr();
            for (Modifier x : Flags.asModifierSet(f)) o.str(x.toString());
            if ((f & Flags.DEFAULT) != 0) o.str("default");
            o.end();
            if ((f & Flags.GENERATEDCONSTR) != 0 || (f & Flags.GENERATED_MEMBER) != 0) o.key("implicit").bool(true);
            if ((f & Flags.DEPRECATED) != 0) o.key("deprecated").bool(true);
            if ((f & Flags.VARARGS) != 0) o.key("varargs").bool(true);
            anns(o, m.annotations);
        }

        void anns(Json o, List<JCAnnotation> as) {
            if (as == null || as.isEmpty()) return;
            o.key("anns").arr();
            for (JCAnnotation a : as) ann(o, a);
            o.end();
        }

        void ann(Json o, JCAnnotation a) {
            o.obj();
            site(o, a);
            o.key("t").num(type(a.annotationType.type));
            o.key("written").str(a.annotationType.toString());
            o.key("args").arr();
            for (JCExpression arg : a.args) {
                o.obj();
                if (arg instanceof JCAssign as) {
                    o.key("name").str(as.lhs.toString());
                    o.key("v");
                    expr(o, as.rhs);
                } else {
                    o.key("name").str("value");
                    o.key("v");
                    expr(o, arg);
                }
                o.end();
            }
            o.end();
            o.end();
        }

        void cls(Json o, JCClassDecl c) {
            ClassSymbol s = c.sym;
            o.obj();
            o.key("kind").str(c.getKind().name());
            site(o, c);
            o.key("name").str(c.name.toString());
            if (s != null) {
                o.key("self").num(ref(s));
                o.key("bin").str(bin(s));
                if (s.owner != null && s.owner.kind == Kinds.Kind.MTH) o.key("local").bool(true);
                if (s.isAnonymous()) o.key("anon").bool(true);
                if (s.isInner()) o.key("inner").bool(true);
            }
            o.key("doc").str(doc(c));
            mods(o, c.mods, s);
            typeParams(o, c.typarams);
            if (s != null) {
                ClassType ct = (ClassType) s.type;
                if (ct.supertype_field != null && ct.supertype_field.hasTag(TypeTag.CLASS)) {
                    o.key("super").num(type(ct.supertype_field));
                }
                // the supertypes that are not there, as the source names them: javac keeps no type of them
                List<JCExpression> named = new ArrayList<>(c.implementing);
                if (c.extending != null) named.add(c.extending);
                named.removeIf(e -> e.type != null && !e.type.isErroneous());
                if (!named.isEmpty()) {
                    o.key("missing").arr();
                    for (JCExpression e : named) o.str((e instanceof JCTypeApply ta ? ta.clazz : e).toString());
                    o.end();
                    o.key("missingOf").arr();
                    for (JCExpression e : named) o.num(e instanceof JCTypeApply ta && ta.arguments.nonEmpty() && ta.arguments.head.type != null ? type(ta.arguments.head.type) : 0);
                    o.end();
                }
                o.key("ifaces").arr();
                if (ct.interfaces_field != null) for (Type t : ct.interfaces_field) o.num(type(t));
                o.end();
                if (!s.getPermittedSubclasses().isEmpty()) {
                    o.key("permits").arr();
                    for (Type p : s.getPermittedSubclasses()) o.num(type(p));
                    o.end();
                }
                if ((s.flags() & Flags.SEALED) != 0) o.key("sealed").bool(true);
            }
            ClassSymbol outer = in;
            in = s;
            o.key("members").arr();
            for (JCTree m : c.defs) member(o, m);
            o.end();
            in = outer;
            o.end();
        }

        void typeParams(Json o, List<JCTypeParameter> tps) {
            if (tps == null || tps.isEmpty()) return;
            o.key("tparams").arr();
            for (JCTypeParameter tp : tps) {
                o.obj();
                o.key("name").str(tp.name.toString());
                o.key("t").num(type(tp.type));
                o.end();
            }
            o.end();
        }

        void member(Json o, JCTree m) {
            switch (m) {
                case JCClassDecl c -> {
                    o.obj();
                    o.key("m").str("class");
                    o.key("class");
                    cls(o, c);
                    o.end();
                }
                case JCMethodDecl md -> {
                    o.obj();
                    o.key("m").str("method");
                    site(o, md);
                    method(o, md);
                    o.end();
                }
                case JCVariableDecl v -> {
                    o.obj();
                    o.key("m").str((v.mods.flags & Flags.ENUM) != 0 ? "constant" : "field");
                    site(o, v);
                    o.key("name").str(v.name.toString());
                    o.key("doc").str(doc(v));
                    mods(o, v.mods, v.sym);
                    if (v.sym != null) {
                        o.key("self").num(ref(v.sym));
                        o.key("t").num(type(v.sym.type));
                        Object cv = v.sym.getConstValue();
                        if (cv != null) {
                            o.key("cv");
                            constant(o, cv);
                        }
                    }
                    if (v.init != null) {
                        o.key("init");
                        expr(o, v.init);
                    }
                    o.end();
                }
                case JCBlock b -> {
                    o.obj();
                    o.key("m").str((b.flags & Flags.STATIC) != 0 ? "static-init" : "init");
                    site(o, b);
                    o.key("body");
                    stmt(o, b);
                    o.end();
                }
                default -> {
                    o.obj();
                    o.key("m").str("other");
                    o.key("kind").str(m.getKind().name());
                    site(o, m);
                    o.end();
                }
            }
        }

        void method(Json o, JCMethodDecl md) {
            MethodSymbol s = md.sym;
            o.key("name").str(md.name.toString());
            o.key("doc").str(doc(md));
            mods(o, md.mods, s);
            typeParams(o, md.typarams);
            if (s != null) {
                o.key("self").num(ref(s));
                if (s.isConstructor()) o.key("ctor").bool(true);
                if ((s.flags() & Flags.COMPACT_RECORD_CONSTRUCTOR) != 0) o.key("compact").bool(true);
                if ((s.flags() & Flags.RECORD) != 0) o.key("record").bool(true);
                o.key("result").num(type(s.getReturnType()));
                o.key("throws").arr();
                for (Type t : s.getThrownTypes()) o.num(type(t));
                o.end();
            }
            o.key("params").arr();
            for (JCVariableDecl p : md.params) var(o, p);
            o.end();
            if (md.recvparam != null) o.key("recvparam").bool(true);
            if (md.defaultValue != null) {
                o.key("default");
                expr(o, md.defaultValue);
            }
            if (md.body != null) {
                o.key("body");
                stmt(o, md.body);
            }
        }

        void var(Json o, JCVariableDecl v) {
            o.obj();
            site(o, v);
            o.key("name").str(v.name.toString());
            if (v.sym != null) {
                o.key("l").num(local(v.sym));
                o.key("t").num(type(v.sym.type));
                if ((v.sym.flags() & Flags.FINAL) != 0) o.key("final").bool(true);
                if ((v.sym.flags() & Flags.EFFECTIVELY_FINAL) != 0) o.key("efinal").bool(true);
                if ((v.sym.flags() & Flags.VARARGS) != 0) o.key("varargs").bool(true);
            }
            if (v.declaredUsingVar()) o.key("inferred").bool(true);
            anns(o, v.mods.annotations);
            if (v.init != null) {
                o.key("init");
                expr(o, v.init);
            }
            o.end();
        }

        String doc(JCTree t) {
            if (cu.docComments == null) return "";
            String d = cu.docComments.getCommentText(t);
            return d == null ? "" : d;
        }

        // ---- statements and expressions: every node is {k, s, e, …} with its kind's fields

        void stmts(Json o, String key, List<? extends JCTree> ts) {
            o.key(key).arr();
            for (JCTree t : ts) stmt(o, t);
            o.end();
        }

        void exprs(Json o, String key, List<? extends JCExpression> ts) {
            o.key(key).arr();
            for (JCExpression t : ts) expr(o, t);
            o.end();
        }

        void opt(Json o, String key, JCTree t) {
            if (t == null) return;
            o.key(key);
            if (t instanceof JCExpression e) expr(o, e);
            else stmt(o, t);
        }

        void head(Json o, JCTree t) {
            String k = t.getKind().name();
            if (!known.contains(k) && unknownKind == null) unknownKind = k;
            o.obj();
            o.key("k").str(k);
            site(o, t);
        }

        void stmt(Json o, JCTree t) {
            if (t instanceof JCExpression e) {
                expr(o, e);
                return;
            }
            head(o, t);
            switch (t) {
                case JCBlock b -> {
                    if ((b.flags & Flags.STATIC) != 0) o.key("static").bool(true);
                    stmts(o, "stmts", b.stats);
                }
                case JCVariableDecl v -> {
                    o.key("var");
                    var(o, v);
                }
                case JCClassDecl c -> {
                    o.key("class");
                    cls(o, c);
                }
                case JCExpressionStatement es -> opt(o, "x", es.expr);
                case JCIf i -> {
                    opt(o, "cond", i.cond);
                    opt(o, "then", i.thenpart);
                    opt(o, "else", i.elsepart);
                }
                case JCWhileLoop w -> {
                    opt(o, "cond", w.cond);
                    opt(o, "body", w.body);
                }
                case JCDoWhileLoop w -> {
                    opt(o, "body", w.body);
                    opt(o, "cond", w.cond);
                }
                case JCForLoop f -> {
                    stmts(o, "init", f.init);
                    opt(o, "cond", f.cond);
                    stmts(o, "step", f.step);
                    opt(o, "body", f.body);
                }
                case JCEnhancedForLoop f -> {
                    o.key("var");
                    var(o, f.var);
                    opt(o, "x", f.expr);
                    if (f.expr.type != null) {
                        // the element type the loop iterates: an array's component, an Iterable's type argument
                        o.key("array").bool(f.expr.type.hasTag(TypeTag.ARRAY));
                    }
                    opt(o, "body", f.body);
                }
                case JCLabeledStatement l -> {
                    o.key("label").str(l.label.toString());
                    opt(o, "body", l.body);
                }
                case JCSwitch s -> {
                    opt(o, "x", s.selector);
                    cases(o, s.cases);
                    if (s.hasUnconditionalPattern) o.key("total").bool(true);
                    if (s.patternSwitch) o.key("patterns").bool(true);
                }
                case JCSynchronized s -> {
                    opt(o, "lock", s.lock);
                    opt(o, "body", s.body);
                }
                case JCTry tr -> {
                    o.key("resources").arr();
                    for (JCTree r : tr.resources) stmt(o, r);
                    o.end();
                    opt(o, "body", tr.body);
                    o.key("catches").arr();
                    for (JCCatch c : tr.catchers) {
                        o.obj();
                        site(o, c);
                        o.key("var");
                        var(o, c.param);
                        o.key("types").arr();
                        if (c.param.vartype instanceof JCTypeUnion u) {
                            for (JCExpression a : u.alternatives) o.num(type(a.type));
                        } else if (c.param.vartype != null) {
                            o.num(type(c.param.vartype.type));
                        }
                        o.end();
                        o.key("body");
                        stmt(o, c.body);
                        o.end();
                    }
                    o.end();
                    opt(o, "finally", tr.finalizer);
                }
                case JCBreak b -> {
                    if (b.label != null) o.key("label").str(b.label.toString());
                }
                case JCYield y -> opt(o, "x", y.value);
                case JCContinue c -> {
                    if (c.label != null) o.key("label").str(c.label.toString());
                }
                case JCReturn r -> opt(o, "x", r.expr);
                case JCThrow th -> opt(o, "x", th.expr);
                case JCAssert a -> {
                    opt(o, "cond", a.cond);
                    opt(o, "detail", a.detail);
                }
                case JCSkip sk -> {
                }
                default -> {
                }
            }
            o.end();
        }

        void cases(Json o, List<JCCase> cs) {
            o.key("cases").arr();
            for (JCCase c : cs) {
                head(o, c);
                o.key("arrow").bool(c.caseKind == CaseTree.CaseKind.RULE);
                o.key("labels").arr();
                for (JCCaseLabel l : c.labels) label(o, l);
                o.end();
                opt(o, "guard", c.guard);
                if (c.caseKind == CaseTree.CaseKind.RULE && c.body != null) {
                    o.key("rule");
                    stmt(o, c.body);
                    if (c.completesNormally) o.key("completes").bool(true);
                } else {
                    stmts(o, "stmts", c.stats);
                    if (c.completesNormally) o.key("completes").bool(true);
                }
                o.end();
            }
            o.end();
        }

        void label(Json o, JCCaseLabel l) {
            head(o, l);
            switch (l) {
                case JCConstantCaseLabel c -> opt(o, "x", c.expr);
                case JCPatternCaseLabel p -> {
                    o.key("pat");
                    pattern(o, p.pat);
                }
                default -> {
                }
            }
            o.end();
        }

        void pattern(Json o, JCPattern p) {
            head(o, p);
            o.key("t").num(type(p.type));
            switch (p) {
                case JCBindingPattern b -> {
                    o.key("var");
                    var(o, b.var);
                }
                case JCRecordPattern r -> {
                    if (r.record != null) o.key("record").num(ref(r.record));
                    o.key("nested").arr();
                    for (JCPattern n : r.nested) pattern(o, n);
                    o.end();
                }
                default -> {
                }
            }
            o.end();
        }

        void expr(Json o, JCExpression x) {
            head(o, x);
            if (x.type != null && !x.type.hasTag(TypeTag.METHOD) && !x.type.hasTag(TypeTag.PACKAGE)
                && !x.type.hasTag(TypeTag.NONE)) {
                o.key("t").num(type(x.type));
                Object cv = x.type.constValue();
                if (cv != null) {
                    o.key("cv");
                    constant(o, cv);
                }
            }
            switch (x) {
                case JCIdent id -> {
                    o.key("name").str(id.name.toString());
                    symRef(o, id.sym);
                }
                case JCFieldAccess fa -> {
                    o.key("name").str(fa.name.toString());
                    symRef(o, fa.sym);
                    opt(o, "x", fa.selected);
                }
                case JCLiteral lit -> {
                    o.key("v");
                    constant(o, lit.value);
                }
                case JCParens p -> opt(o, "x", p.expr);
                case JCAssign a -> {
                    opt(o, "lhs", a.lhs);
                    opt(o, "rhs", a.rhs);
                }
                case JCAssignOp a -> {
                    opt(o, "lhs", a.lhs);
                    opt(o, "rhs", a.rhs);
                    if (a.operator != null) o.key("op").num(ref(a.operator));
                }
                case JCUnary u -> {
                    opt(o, "x", u.arg);
                    if (u.operator != null) o.key("op").num(ref(u.operator));
                }
                case JCBinary b -> {
                    opt(o, "x", b.lhs);
                    opt(o, "y", b.rhs);
                    if (b.operator != null) o.key("op").num(ref(b.operator));
                }
                case JCConditional c -> {
                    opt(o, "cond", c.cond);
                    opt(o, "then", c.truepart);
                    opt(o, "else", c.falsepart);
                }
                case JCMethodInvocation mi -> {
                    Symbol s = TreeInfo.symbol(mi.meth);
                    callee(o, s, mi.meth, mi.args);
                    if (mi.meth instanceof JCFieldAccess fa) {
                        o.key("name").str(fa.name.toString());
                        opt(o, "recv", fa.selected);
                    } else if (mi.meth instanceof JCIdent id) {
                        o.key("name").str(id.name.toString());
                    }
                    if (mi.meth.type instanceof MethodType mt) {
                        o.key("ptypes").arr();
                        for (Type t : mt.argtypes) o.num(type(t));
                        o.end();
                    }
                    if (mi.varargsElement != null) o.key("varargs").num(type(mi.varargsElement));
                    exprs(o, "args", mi.args);
                }
                case JCNewClass nc -> {
                    callee(o, nc.constructor, nc, nc.args);
                    opt(o, "outer", nc.encl);
                    if (nc.constructorType instanceof MethodType mt) {
                        o.key("ptypes").arr();
                        for (Type t : mt.argtypes) o.num(type(t));
                        o.end();
                    }
                    if (nc.varargsElement != null) o.key("varargs").num(type(nc.varargsElement));
                    exprs(o, "args", nc.args);
                    if (nc.def != null) {
                        o.key("class");
                        cls(o, nc.def);
                    }
                }
                case JCNewArray na -> {
                    if (na.elemtype != null) o.key("elem").num(type(na.elemtype.type));
                    exprs(o, "dims", na.dims);
                    if (na.elems != null) exprs(o, "elems", na.elems);
                }
                case JCArrayAccess aa -> {
                    opt(o, "x", aa.indexed);
                    opt(o, "index", aa.index);
                }
                case JCTypeCast tc -> {
                    o.key("to").num(type(tc.clazz.type));
                    Type from = tc.expr.type, to = tc.clazz.type;
                    if (from != null && to != null && !from.isErroneous() && !to.isErroneous() && !from.isPrimitive()
                        && !to.isPrimitive() && !types.isSubtype(types.erasure(from), types.erasure(to))) {
                        o.key("narrow").bool(true); // checked at run time: a ClassCastException when it fails
                    }
                    opt(o, "x", tc.expr);
                }
                case JCInstanceOf io -> {
                    opt(o, "x", io.expr);
                    if (io.pattern instanceof JCPattern p) {
                        o.key("pat");
                        pattern(o, p);
                    } else if (io.pattern != null) {
                        o.key("test").num(type(io.pattern.type));
                    }
                }
                case JCLambda l -> {
                    o.key("params").arr();
                    for (JCVariableDecl p : l.params) var(o, p);
                    o.end();
                    o.key("expr").bool(l.getBodyKind() == LambdaExpressionTree.BodyKind.EXPRESSION);
                    opt(o, "body", l.body);
                    target(o, l.type);
                }
                case JCMemberReference mr -> {
                    symRef(o, mr.sym);
                    o.key("mode").str(mr.mode.name());
                    o.key("refkind").str(mr.kind == null ? "" : mr.kind.name());
                    opt(o, "x", mr.expr);
                    target(o, mr.type);
                    if (mr.varargsElement != null) o.key("varargs").num(type(mr.varargsElement));
                }
                case JCSwitchExpression se -> {
                    opt(o, "x", se.selector);
                    cases(o, se.cases);
                    if (se.hasUnconditionalPattern) o.key("total").bool(true);
                    if (se.patternSwitch) o.key("patterns").bool(true);
                }
                case JCAnnotation a -> {
                    o.key("ann");
                    ann(o, a);
                }
                case JCPrimitiveTypeTree pt -> {
                }
                case JCArrayTypeTree at -> {
                }
                case JCTypeApply ta -> {
                }
                case JCErroneous er -> {
                }
                default -> {
                }
            }
            o.end();
        }

        // the functional interface a lambda or method reference is converted to, and the method it implements
        void target(Json o, Type t) {
            if (t == null || t.isErroneous()) return;
            o.key("target").num(type(t));
            if (t.tsym == null) return; // a target with no class (javac's recovery type): no descriptor to find
            try {
                Symbol d = types.findDescriptorSymbol(t.tsym);
                if (d != null) o.key("sam").num(ref(d));
            } catch (Types.FunctionDescriptorLookupError e) {
                // not a functional interface (an intersection javac reports itself): no descriptor
            }
        }

        void symRef(Json o, Symbol s) {
            if (s == null) return;
            // javac's symbol of a name it could not resolve: an error symbol, a class of an erroneous type, or its
            // unknown symbol (<any?>, of the UNKNOWN type, which javac gives a name in the arguments of a constructor
            // call it could not resolve)
            if (s.kind == Kinds.Kind.ERR || s.type == null || s.type.isErroneous() || s == syms.unknownSymbol
                || s.type.hasTag(TypeTag.UNKNOWN)) {
                o.key("unresolved").bool(true);
                return;
            }
            if (s.kind == Kinds.Kind.VAR && isLocal(s)) {
                o.key("l").num(local(s));
                return;
            }
            o.key("ref").num(ref(s));
        }

        /**
         * The method or constructor a call names. javac takes a value of a class that is not there for one of any type,
         * so where a parameter or an argument is one, the overload it names is the first it met, not the one the
         * source calls. The callee is then the one overload the types leave (fits), or the one whose parameters are
         * the arguments' own types as written; otherwise it is unresolved. An overload the call's place cannot reach is
         * none of them (reached). by is what the call names it with: a method's name, or the creation.
         */
        void callee(Json o, Symbol s, JCExpression by, List<JCExpression> args) {
            if (!(s instanceof MethodSymbol m) || m.type == null || !(m.owner instanceof ClassSymbol oc) || m.type.hasTag(TypeTag.UNKNOWN)
                || !m.type.isErroneous() && args.stream().allMatch(a -> a.type != null && !a.type.isErroneous() && supertypesKnown(a.type))) {
                symRef(o, s);
                return;
            }
            // no type of the call is missing itself, only a supertype of an argument: the overload javac names stands unless
            // another may be meant
            boolean named = !m.type.isErroneous() && args.stream().noneMatch(a -> a.type == null || a.type.isErroneous());
            boolean above = switch (by) { // a superclass's, named as such
                case JCNewClass nc -> nc.def != null;
                case JCFieldAccess fa when !m.isConstructor() -> TreeInfo.name(fa.selected) == m.name.table.names._super;
                default -> m.isConstructor();
            };
            List<MethodSymbol> left = new ArrayList<>(), exact = new ArrayList<>();
            boolean known = true; // every class whose members may be named is there
            for (ClassSymbol site : sites(m, oc, by)) {
                for (Type t : m.isConstructor() ? com.sun.tools.javac.util.List.of(oc.type) : types.closure(oc.type)) {
                    if (!(t.tsym instanceof ClassSymbol c)) continue;
                    known = known && (m.isConstructor() || supersKnown(c));
                    for (Symbol x : named(c, m.name)) {
                        if (!(x instanceof MethodSymbol mx) || mx.type == null || left.stream().anyMatch(y -> y.owner != mx.owner
                            && sig(y).equals(sig(mx)) && y.overrides(mx, oc, types, false))) continue;
                        int reached = reached(mx, site, above);
                        if (reached < 0) continue;
                        int fit = fits(mx, args);
                        if (fit >= 0) left.add(mx);
                        if (fit > 0 && reached > 0) exact.add(mx);
                    }
                }
                if (!left.isEmpty()) break;
            }
            MethodSymbol got = (known || named) && left.size() == 1 ? left.get(0) : exact.size() == 1 ? exact.get(0) : null;
            if (got == null || got != m && got.isVarArgs()) {
                o.key("unresolved").bool(true);
                return;
            }
            o.key("ref").num(ref(got));
        }

        /**
         * The classes a call may name m, a member of oc, as a member of, the first that has one it reaches: the class of
         * what it is called on; for a bare name, each class around the call that has m, from the inside out.
         */
        List<ClassSymbol> sites(MethodSymbol m, ClassSymbol oc, JCExpression by) {
            List<ClassSymbol> out = new ArrayList<>();
            if (!m.isConstructor() && by instanceof JCFieldAccess fa) {
                Type t = fa.selected.type;
                while (t != null && t.hasTag(TypeTag.TYPEVAR)) t = t.getUpperBound();
                if (t != null && t.tsym instanceof ClassSymbol c) out.add(c);
            } else if (!m.isConstructor()) {
                for (ClassSymbol c = in; c != null; c = c.owner.enclClass()) if (c.isSubClass(oc, types)) out.add(c);
            }
            if (out.isEmpty()) out.add(oc); // a constructor, or a static import
            return out;
        }

        /**
         * Whether a call in class in may name m as a member of site (JLS 6.6; a private member and one of another package
         * are not inherited, 8.2): -1 no, 1 yes, 0 where a missing supertype leaves it open. above: the call names a
         * superclass's member as such (super.m(), super(), an anonymous class's constructor).
         */
        int reached(MethodSymbol m, ClassSymbol site, boolean above) {
            long access = m.flags() & Flags.AccessFlags;
            if (access == Flags.PUBLIC) return 1;
            if (in == null) return 0;
            if (access == Flags.PRIVATE) {
                return topLevel(in) == topLevel((ClassSymbol) m.owner) && m.isInheritedIn(site, types) ? 1 : -1;
            }
            if (in.packge() == m.packge()) return access == Flags.PROTECTED || m.isInheritedIn(site, types) ? 1 : -1;
            if (access != Flags.PROTECTED) return -1;
            if (above) return 1;
            if (m.isConstructor()) return -1;
            // from another package: in a subclass of its class, and unless it is static, on a value of that subclass
            int out = -1;
            for (ClassSymbol c = in; c != null; c = c.owner.enclClass()) {
                if (c.isInterface()) continue;
                int on = m.isStatic() ? 1 : subclass(site, c);
                out = Math.max(out, Math.min(subclass(c, (ClassSymbol) m.owner), on));
            }
            return out;
        }

        // whether c is of, or extends or implements, base: -1 no, 1 yes, 0 where a supertype of c is missing
        int subclass(ClassSymbol c, ClassSymbol base) {
            return c.isSubClass(base, types) ? 1 : supertypesKnown(c.type) ? -1 : 0;
        }

        // the members of c called name: javac's, and those its source declares that javac left out, taking a parameter of a
        // class that is not there for the same as any other overload's
        Set<Symbol> named(ClassSymbol c, com.sun.tools.javac.util.Name name) {
            Set<Symbol> out = new LinkedHashSet<>();
            for (Symbol x : c.members().getSymbolsByName(name)) out.add(x);
            if (trees.getTree(c) instanceof JCClassDecl d) {
                for (JCTree t : d.defs) if (t instanceof JCMethodDecl md && md.name == name && md.sym != null) out.add(md.sym);
            }
            return out;
        }

        // whether each class c names as its superclass or interface is there
        static boolean supersKnown(ClassSymbol c) {
            if (c.getSuperclass() != null && !there(c.getSuperclass())) return false;
            for (Type i : c.getInterfaces()) if (!there(i)) return false;
            return true;
        }

        // whether the class of t is there: a class file names others, which javac looks for only when they are asked for
        static boolean there(Type t) {
            if (t.isErroneous()) return false;
            if (t.tsym == null) return true;
            try {
                t.tsym.complete();
            } catch (Symbol.CompletionFailure e) {
                return false;
            }
            return !t.tsym.type.isErroneous();
        }

        /**
         * Whether everything a value of type a is, is there: no supertype of its class is missing. Only then is it known
         * not to be of a class it does not name. A library that is there may have a superclass in one that is not.
         */
        boolean supertypesKnown(Type a) {
            while (a.hasTag(TypeTag.ARRAY) || a.hasTag(TypeTag.TYPEVAR)) a = a.hasTag(TypeTag.ARRAY) ? types.elemtype(a) : a.getUpperBound();
            if (a.isPrimitive() || a.hasTag(TypeTag.BOT) || a.hasTag(TypeTag.NONE) || a.hasTag(TypeTag.VOID)) return true;
            return a.tsym instanceof ClassSymbol c && there(a) && allSupersKnown(c, new HashSet<>());
        }

        private static boolean allSupersKnown(ClassSymbol c, Set<ClassSymbol> seen) {
            if (!seen.add(c)) return true;
            if (!supersKnown(c)) return false;
            if (c.getSuperclass() != null && c.getSuperclass().tsym instanceof ClassSymbol s && !allSupersKnown(s, seen)) return false;
            for (Type i : c.getInterfaces()) if (!(i.tsym instanceof ClassSymbol s) || !allSupersKnown(s, seen)) return false;
            return true;
        }

        /** Whether a call with args may name m: -1 no, 0 it may, 1 each parameter is its argument's own type. */
        int fits(MethodSymbol m, List<JCExpression> args) {
            List<Type> ps = types.erasure(m.type).getParameterTypes();
            if (m.isVarArgs() ? args.size() < ps.size() - 1 : args.size() != ps.size()) return -1;
            if (m.isVarArgs()) return 0;
            int out = 1;
            for (int i = 0; i < ps.size(); i++) {
                Type p = ps.get(i), a = args.get(i).type;
                boolean missing = a == null || a.isErroneous();
                if (p.isErroneous() && missing) {
                    String w = written(args.get(i));
                    if (w == null || !w.equals(qualified(written(m, i), top(m)))) out = 0;
                } else if (missing || a.hasTag(TypeTag.BOT) || a.hasTag(TypeTag.NONE)) {
                    out = 0;
                } else if (p.isErroneous()) {
                    if (supertypesKnown(a)) return -1; // the class that is not there is none of them
                    out = 0;
                } else if (!types.isConvertible(types.erasure(a), p)) {
                    // a missing supertype may be p, or have it as one, unless p has no subtypes
                    if (supertypesKnown(a) || p.isPrimitive() || p.hasTag(TypeTag.ARRAY) || (p.tsym.flags() & Flags.FINAL) != 0) return -1;
                    out = 0;
                } else if (!types.isSameType(types.erasure(a), p)) {
                    out = 0;
                }
            }
            return out;
        }

        /** Parameter i of m as its declaration writes its type, without type arguments; null when m has no source. */
        String written(MethodSymbol m, int i) {
            if (!(declaration(m) instanceof JCMethodDecl d) || i >= d.params.size()) return null;
            JCTree t = d.params.get(i).vartype;
            for (JCTypeParameter tp : d.typarams) { // a type parameter of the method is erased to its bound
                if (t instanceof JCIdent id && id.name == tp.name && tp.bounds.nonEmpty()) t = tp.bounds.head;
            }
            return typeName(t);
        }

        /** The class argument x is of, as the source of its variable, method or creation writes it, qualified; or null. */
        String written(JCExpression x) {
            switch (TreeInfo.skipParens(x)) {
                case JCNewClass n -> {
                    return n.def != null ? null : qualified(typeName(n.clazz), cu);
                }
                case JCTypeCast c -> {
                    return qualified(typeName(c.clazz), cu);
                }
                case JCMethodInvocation mi -> {
                    return null; // which overload it is may itself be open
                }
                case JCExpression e -> {
                    if (!(TreeInfo.symbol(e) instanceof VarSymbol v)) return null;
                    if (!(declaration(v) instanceof JCVariableDecl vd) || vd.declaredUsingVar()) return null;
                    return qualified(typeName(vd.vartype), isLocal(v) ? cu : top(v));
                }
            }
        }

        static String typeName(JCTree t) {
            return switch (t) {
                case null -> null;
                case JCTypeApply a -> typeName(a.clazz);
                case JCAnnotatedType a -> typeName(a.underlyingType);
                case JCArrayTypeTree a -> typeName(a.elemtype) + "[]";
                default -> t.toString();
            };
        }

        /**
         * The tree that declares s, a local variable of this file or a member of a class; null when it has no source.
         * javac's own look-up reads the file, or the class with its bodies, through for each symbol asked.
         */
        JCTree declaration(Symbol s) {
            if (isLocal(s)) {
                if (localDecls == null) {
                    Map<Symbol, JCTree> found = localDecls = new IdentityHashMap<>();
                    scans++;
                    new TreeScanner() {
                        @Override
                        public void visitVarDef(JCVariableDecl d) {
                            if (d.sym != null && isLocal(d.sym)) found.putIfAbsent(d.sym, d);
                            super.visitVarDef(d);
                        }
                    }.scan(cu);
                }
                return localDecls.get(s);
            }
            if (!(s.owner instanceof ClassSymbol c)) return null;
            Map<Symbol, JCTree> found = memberDecls.get(c);
            if (found == null) {
                memberDecls.put(c, found = new IdentityHashMap<>());
                scans++;
                if (trees.getTree(c) instanceof JCClassDecl d) {
                    for (JCTree t : d.defs) {
                        Symbol of = t instanceof JCMethodDecl md ? md.sym : t instanceof JCVariableDecl vd ? vd.sym : null;
                        if (of != null) found.putIfAbsent(of, t);
                    }
                }
            }
            return found.get(s);
        }

        /** The file that declares member s; null when it has no source. */
        JCCompilationUnit top(Symbol s) {
            var env = enter.getEnv(s.enclClass());
            return env == null ? null : env.toplevel;
        }

        // name with its first part as unit u imports it
        static String qualified(String name, JCCompilationUnit u) {
            if (name == null || u == null) return name;
            int dot = name.indexOf('.'), end = dot < 0 ? name.replace("[]", "").length() : dot;
            for (JCTree t : u.getImports()) {
                JCImport im = (JCImport) t;
                String q = im.getQualifiedIdentifier().toString();
                if (!im.isStatic() && q.endsWith("." + name.substring(0, end))) return q + name.substring(end);
            }
            return name;
        }

        static boolean isLocal(Symbol s) {
            return s.owner != null && (s.owner.kind == Kinds.Kind.MTH || s.owner.kind == Kinds.Kind.VAR);
        }

        int local(Symbol s) {
            return locals.computeIfAbsent(s, k -> locals.size() + 1);
        }

        void constant(Json o, Object v) {
            switch (v) {
                case null -> o.nul();
                case String s -> o.str(s);
                case Boolean b -> o.bool(b);
                case Character c -> o.str(String.valueOf(c));
                case Integer n -> o.raw(n.toString());
                case Long n -> o.raw(n.toString());
                case Short n -> o.raw(n.toString());
                case Byte n -> o.raw(n.toString());
                case Float f -> o.str(f.toString());
                case Double d -> o.str(d.toString());
                default -> o.str(v.toString());
            }
        }

        // ---- the type and reference tables

        int type(Type t) {
            if (t == null) return 0;
            String key = typeKey(t);
            Integer i = typeIdx.get(key);
            if (i != null) return i;
            Json e = new Json();
            e.obj();
            switch (t.getTag()) {
                case BYTE, SHORT, INT, LONG, CHAR, FLOAT, DOUBLE, BOOLEAN, VOID -> e.key("p").str(t.getTag().name()
                    .toLowerCase(Locale.ROOT));
                case BOT -> e.key("p").str("null");
                case ARRAY -> e.key("arr").num(type(((ArrayType) t).elemtype));
                case CLASS -> {
                    ClassType ct = (ClassType) t;
                    if (ct.isIntersection()) {
                        e.key("and").arr();
                        for (Type b : ((IntersectionClassType) ct).getComponents()) e.num(type(b));
                        e.end();
                    } else if (ct.isUnion()) {
                        e.key("or").arr();
                        for (Type b : ((UnionClassType) ct).getAlternativeTypes()) e.num(type(b));
                        e.end();
                    } else {
                        e.key("c").num(ref(ct.tsym));
                        if (!ct.getTypeArguments().isEmpty()) {
                            e.key("args").arr();
                            for (Type a : ct.getTypeArguments()) e.num(type(a));
                            e.end();
                        }
                        if (ct.getEnclosingType() != null && ct.getEnclosingType().hasTag(TypeTag.CLASS)) {
                            e.key("outer").num(type(ct.getEnclosingType()));
                        }
                    }
                }
                case TYPEVAR -> {
                    TypeVar tv = (TypeVar) t;
                    e.key("var").str(tv.tsym.name.toString());
                    e.key("bound").num(type(types.erasure(tv)));
                }
                case WILDCARD -> {
                    WildcardType w = (WildcardType) t;
                    e.key("wild").str(w.kind.name());
                    if (w.type != null) e.key("bound").num(type(w.type));
                }
                case ERROR -> {
                    e.key("err").str(t.tsym == null ? "" : t.tsym.getQualifiedName().toString());
                }
                default -> e.key("other").str(t.getTag().name());
            }
            e.end();
            typeN++;
            typeTab.at(typeN, e.toString());
            typeIdx.put(key, typeN);
            return typeN;
        }

        // two types with one key are one entry: a type's tag, its class's flat name and its arguments' keys
        String typeKey(Type t) {
            StringBuilder b = new StringBuilder();
            typeKey(t, b, 0);
            return b.toString();
        }

        void typeKey(Type t, StringBuilder b, int depth) {
            if (depth > 64) { // a recursive bound (T extends Comparable<T>) is named by its variable past this depth
                b.append('…');
                return;
            }
            b.append(t.getTag().name()).append('(');
            switch (t.getTag()) {
                case CLASS -> {
                    ClassType ct = (ClassType) t;
                    if (ct.isIntersection() || ct.isUnion()) {
                        for (Type c : ct.isIntersection() ? ((IntersectionClassType) ct).getComponents()
                            : ((UnionClassType) ct).getAlternativeTypes()) {
                            typeKey(c, b, depth + 1);
                        }
                    } else {
                        b.append(((ClassSymbol) ct.tsym).flatname);
                        for (Type a : ct.getTypeArguments()) typeKey(a, b, depth + 1);
                        if (ct.getEnclosingType() != null && ct.getEnclosingType().hasTag(TypeTag.CLASS)) {
                            b.append('^');
                            typeKey(ct.getEnclosingType(), b, depth + 1);
                        }
                    }
                }
                case ARRAY -> typeKey(((ArrayType) t).elemtype, b, depth + 1);
                case TYPEVAR -> b.append(t.tsym.name).append('@').append(System.identityHashCode(t.tsym));
                case WILDCARD -> {
                    WildcardType w = (WildcardType) t;
                    b.append(w.kind.name());
                    if (w.type != null) typeKey(w.type, b, depth + 1);
                }
                case ERROR -> b.append(t.tsym == null ? "" : t.tsym.getQualifiedName());
                default -> {
                }
            }
            b.append(')');
        }

        int ref(Symbol s) {
            Integer i = refIdx.get(s);
            if (i != null) return i;
            int idx = ++refN;
            refIdx.put(s, idx);
            // written after its index is taken: a reference names others (its owner's type) that may name it back
            Json e = new Json();
            e.obj();
            e.key("kind").str(s.getKind().name());
            e.key("name").str(s.name.toString());
            long f = s.flags();
            if ((f & Flags.STATIC) != 0) e.key("static").bool(true);
            if ((f & Flags.FINAL) != 0) e.key("final").bool(true);
            if ((f & Flags.ABSTRACT) != 0) e.key("abstract").bool(true);
            if ((f & Flags.PRIVATE) != 0) e.key("access").str("private");
            else if ((f & Flags.PUBLIC) != 0) e.key("access").str("public");
            else if ((f & Flags.PROTECTED) != 0) e.key("access").str("protected");
            if ((f & Flags.DEFAULT) != 0) e.key("default").bool(true);
            if ((f & Flags.VARARGS) != 0) e.key("varargs").bool(true);
            if ((f & Flags.SYNTHETIC) != 0) e.key("synthetic").bool(true);
            switch (s) {
                case ClassSymbol c -> {
                    e.key("bin").str(bin(c));
                    e.key("q").str(c.getQualifiedName().toString());
                    e.key("pkg").str(c.packge().getQualifiedName().toString());
                    origin(e, c);
                    if ((f & Flags.SEALED) != 0) e.key("sealed").bool(true);
                    if (c.isInterface()) e.key("iface").bool(true);
                    if (c.owner != null && c.owner.kind == Kinds.Kind.TYP) e.key("owner").num(ref(c.owner));
                }
                case MethodSymbol m -> {
                    if (m.owner instanceof ClassSymbol oc) {
                        e.key("owner").num(ref(oc));
                        origin(e, oc);
                    }
                    if (m instanceof OperatorSymbol) e.key("operator").bool(true);
                    // javac's operator of an erroneous operation has no method type
                    if (m.type != null && m.type.getReturnType() != null) {
                        e.key("sig").str(sig(m));
                        String match = slots(m);
                        if (match != null) e.key("match").str(match);
                        e.key("result").num(type(types.erasure(m.getReturnType())));
                        e.key("params").arr();
                        for (Type p : types.erasure(m.type).getParameterTypes()) e.num(type(p));
                        e.end();
                    }
                }
                case VarSymbol v -> {
                    if (v.owner instanceof ClassSymbol oc) {
                        e.key("owner").num(ref(oc));
                        origin(e, oc);
                    }
                    e.key("t").num(type(v.type));
                    Object cv = v.getConstValue();
                    if (cv != null) {
                        e.key("cv");
                        constant(e, cv);
                    }
                }
                case PackageSymbol p -> e.key("q").str(p.getQualifiedName().toString());
                default -> {
                }
            }
            e.end();
            refTab.at(idx, e.toString());
            return idx;
        }

        // where a class's code is: the batch's own source ("unit"), another source of the unit read from the source
        // path ("source"), or a library (the platform: "jdk" with its module)
        void origin(Json e, ClassSymbol c) {
            if (c == syms.arrayClass) { // an array's length and clone: the language's own
                e.key("origin").str("array");
                return;
            }
            ClassSymbol top = c.outermostClass();
            if (top.sourcefile != null && top.sourcefile.getKind() == JavaFileObject.Kind.SOURCE
                && top.classfile == top.sourcefile) {
                e.key("origin").str("source");
            } else {
                e.key("origin").str("jdk");
                if (top.packge().modle != null) e.key("module").str(top.packge().modle.name.toString());
            }
        }

        // the override slots an instance method fills: the name and erased parameters of each method it overrides that
        // overrides none (JLS 8.4.8.1), itself when it overrides none; sorted, one per line. A call through any of
        // them reaches the methods of every subtype that fill it. Null for a method no subtype replaces by overriding
        // it (static, private, a constructor, an initializer).
        String slots(MethodSymbol m) {
            if ((m.flags() & (Flags.STATIC | Flags.PRIVATE)) != 0 || m.isConstructor() || m.name == m.name.table.names.clinit
                || !(m.owner instanceof ClassSymbol origin)) {
                return null;
            }
            String have = slots.get(m);
            if (have != null) return have;
            java.util.List<MethodSymbol> over = new ArrayList<>();
            over.add(m);
            for (Type t : types.closure(origin.type)) {
                if (t.tsym == origin || !(t.tsym instanceof ClassSymbol c)) continue;
                for (Symbol x : c.members().getSymbolsByName(m.name)) {
                    if (x instanceof MethodSymbol mx && (mx.flags() & (Flags.STATIC | Flags.PRIVATE)) == 0
                        && mx.type != null && m.overrides(mx, origin, types, false)) {
                        over.add(mx);
                    }
                }
            }
            java.util.TreeSet<String> roots = new java.util.TreeSet<>();
            for (MethodSymbol r : over) {
                boolean root = true;
                for (MethodSymbol x : over) {
                    if (x != r && r.owner != x.owner && r.overrides(x, (ClassSymbol) r.owner, types, false)) {
                        root = false;
                        break;
                    }
                }
                if (root) roots.add(r.name + sig(r));
            }
            String out = String.join("\n", roots);
            slots.put(m, out);
            return out;
        }

        String sig(MethodSymbol m) {
            StringBuilder b = new StringBuilder("(");
            boolean first = true;
            int i = 0;
            for (Type p : types.erasure(m.type).getParameterTypes()) {
                if (!first) b.append(',');
                first = false;
                String w = p.isErroneous() ? written(m, i) : null;
                b.append(w == null ? erasedName(p) : w);
                i++;
            }
            return b.append(')').toString();
        }

        String erasedName(Type t) {
            return switch (t.getTag()) {
                case ARRAY -> erasedName(((ArrayType) t).elemtype) + "[]";
                case CLASS -> ((ClassSymbol) t.tsym).flatname.toString();
                default -> t.toString();
            };
        }
    }

    /** Byte offsets of a file's characters: javac's positions count UTF-16 units, the index's sites bytes. */
    static final class Bytes {
        final int[] at; // null when every character is one byte

        Bytes(CharSequence text) {
            boolean ascii = true;
            for (int i = 0; i < text.length(); i++) {
                if (text.charAt(i) >= 0x80) {
                    ascii = false;
                    break;
                }
            }
            if (ascii) {
                at = null;
                return;
            }
            at = new int[text.length() + 1];
            int b = 0;
            for (int i = 0; i < text.length(); i++) {
                at[i] = b;
                char c = text.charAt(i);
                if (c < 0x80) b += 1;
                else if (c < 0x800) b += 2;
                else if (Character.isHighSurrogate(c) && i + 1 < text.length()
                    && Character.isLowSurrogate(text.charAt(i + 1))) {
                    b += 4;
                    at[++i] = b; // the low surrogate is inside the 4-byte character
                } else b += 3;
            }
            at[text.length()] = b;
        }

        int at(int pos) {
            if (at == null) return pos;
            return at[Math.min(Math.max(pos, 0), at.length - 1)];
        }
    }

    /** A JSON writer with no escape it does not need. */
    static final class Json {
        private final StringBuilder b = new StringBuilder();
        private final ArrayDeque<Boolean> first = new ArrayDeque<>();
        private final ArrayDeque<Character> close = new ArrayDeque<>();
        private boolean afterKey;
        // table rows set by index (a reference's entry is written after the entries it names)
        private ArrayList<String> rows;

        private void sep() {
            if (afterKey) {
                afterKey = false;
                return;
            }
            if (!first.isEmpty()) {
                if (!first.peek()) b.append(',');
                first.pop();
                first.push(false);
            }
        }

        Json obj() {
            sep();
            b.append('{');
            first.push(true);
            close.push('}');
            return this;
        }

        Json arr() {
            sep();
            b.append('[');
            first.push(true);
            close.push(']');
            return this;
        }

        // end closes the innermost object or array
        Json end() {
            first.pop();
            b.append(close.pop());
            return this;
        }

        Json key(String k) {
            sep();
            str0(k);
            b.append(':');
            afterKey = true;
            return this;
        }

        Json str(String s) {
            sep();
            str0(s);
            return this;
        }

        Json num(long n) {
            sep();
            b.append(n);
            return this;
        }

        Json bool(boolean v) {
            sep();
            b.append(v);
            return this;
        }

        Json nul() {
            sep();
            b.append("null");
            return this;
        }

        Json raw(String s) {
            sep();
            b.append(s);
            return this;
        }

        void at(int idx, String row) {
            if (rows == null) rows = new ArrayList<>();
            while (rows.size() < idx) rows.add(null);
            rows.set(idx - 1, row);
        }

        // done is the table as a JSON array of the rows set by at
        String done(String open, String close) {
            if (rows == null) return open + close;
            StringBuilder r = new StringBuilder(open);
            for (int i = 0; i < rows.size(); i++) {
                if (i > 0) r.append(',');
                r.append(rows.get(i));
            }
            return r.append(close).toString();
        }

        String close() {
            return b.toString();
        }

        private void str0(String s) {
            b.append('"');
            for (int i = 0; i < s.length(); i++) {
                char c = s.charAt(i);
                switch (c) {
                    case '"' -> b.append("\\\"");
                    case '\\' -> b.append("\\\\");
                    case '\n' -> b.append("\\n");
                    case '\r' -> b.append("\\r");
                    case '\t' -> b.append("\\t");
                    default -> {
                        if (c < 0x20 || Character.isSurrogate(c) && !validSurrogate(s, i)) {
                            b.append(String.format("\\u%04x", (int) c));
                        } else b.append(c);
                    }
                }
            }
            b.append('"');
        }

        private static boolean validSurrogate(String s, int i) {
            char c = s.charAt(i);
            if (Character.isHighSurrogate(c)) return i + 1 < s.length() && Character.isLowSurrogate(s.charAt(i + 1));
            return i > 0 && Character.isHighSurrogate(s.charAt(i - 1));
        }

        @Override
        public String toString() {
            return b.toString();
        }
    }
}
