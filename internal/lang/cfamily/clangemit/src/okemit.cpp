// okemit is the clang emitter of the code index: a clang plugin that replaces clang's action with a dump of the
// translation unit's resolved syntax tree, restricted to code under the checkout root, as one JSON document on
// stdout. It knows no index vocabulary: every node is written with clang's own class name, source range, type,
// the declaration it references (resolved by clang), its operator or cast kind and its children in clang's order
// (null where clang has no child). What a class means is the Go side's table (lang/cfamily). Output order is the
// traversal order, so the same input gives the same bytes.
//
// A header may be absent. In C, a name nothing declares is given a declaration to go on with (StandIns), all that is
// said through it is written as not known, and text clang still cannot read is written in its place with the names in it
// (Emitter::lost). In C++, a body with an error in it is marked, and given up by the reader.
//
// Run: clang -fsyntax-only -fplugin=okemit.so -Xclang -plugin -Xclang okemit -Xclang -plugin-arg-okemit
//      -Xclang root=<abs checkout> [-Xclang -plugin-arg-okemit -Xclang stub=<abs empty directory>] <flags> <file>
#include <algorithm>
#include <map>
#include <string>

#include "clang/AST/ASTConsumer.h"
#include "clang/AST/DeclCXX.h"
#include "clang/AST/Expr.h"
#include "clang/AST/ExprCXX.h"
#include "clang/AST/RecursiveASTVisitor.h"
#include "clang/AST/Stmt.h"
#include "clang/Frontend/CompilerInstance.h"
#include "clang/Frontend/FrontendPluginRegistry.h"
#include "clang/Index/USRGeneration.h"
#include "clang/Lex/HeaderSearchOptions.h"
#include "clang/Lex/Lexer.h"
#include "clang/Lex/PPCallbacks.h"
#include "clang/Lex/Preprocessor.h"
#include "clang/Sema/ExternalSemaSource.h"
#include "clang/Sema/Lookup.h"
#include "clang/Sema/Scope.h"
#include "clang/Sema/Sema.h"
#include "clang/Sema/SemaConsumer.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/Path.h"
#include "llvm/Support/VirtualFileSystem.h"
#include "llvm/Support/raw_ostream.h"

#include <set>
#include <string>
#include <vector>

using namespace clang;

namespace {

void str(llvm::raw_ostream &os, llvm::StringRef s) {
  os << '"';
  for (unsigned char c : s) {
    switch (c) {
    case '"': os << "\\\""; break;
    case '\\': os << "\\\\"; break;
    case '\n': os << "\\n"; break;
    case '\r': os << "\\r"; break;
    case '\t': os << "\\t"; break;
    default:
      if (c < 0x20) {
        char buf[8];
        snprintf(buf, sizeof buf, "\\u%04x", c);
        os << buf;
      } else {
        os << c;
      }
    }
  }
  os << '"';
}

// Absent is an include directive naming a file that is nowhere on the unit's include path: where it is written
// and the name as written.
struct Absent {
  SourceLocation hash;
  SourceLocation end;
  std::string name;
};

// Include is an include directive the preprocessor ran: where it is written, the name as written, and the
// checkout-relative path of the file it entered ("" for a file outside the checkout or an absent one).
struct Include {
  SourceLocation hash;
  SourceLocation end;
  std::string name;
  std::string to;
};

// Tok is one token of the expanded stream: its offset in the file (its expansion's, for one a macro writes), its kind
// and, for an identifier or a keyword, its name.
struct Tok {
  unsigned off;
  tok::TokenKind kind;
  const IdentifierInfo *name;
};

// PPFacts are what the preprocessor did that the tree does not show: the conditional arms it skipped, the files it
// entered, the includes it ran and the includes it could not find.
struct PPFacts {
  std::vector<SourceRange> skipped;
  std::vector<SourceLocation> entered;
  std::vector<Include> includes;
  std::vector<Absent> absent;
  bool erred = false; // clang reported an error: from here on a declaration may be invalid
  // named are the identifiers of the expanded token stream after the first error, per file in offset order (a
  // token a macro writes has its expansion's offset): what Emitter::mentions reads
  std::map<FileID, std::vector<std::pair<unsigned, const IdentifierInfo *>>> named;
  // tokens is the expanded token stream of a C unit's checkout files, per file in offset order, and before the kind of
  // the token before each identifier, by the identifier's location: what StandIns and Emitter::lost read
  std::map<FileID, std::vector<Tok>> tokens;
  llvm::DenseMap<unsigned, tok::TokenKind> before;
  std::vector<SourceLocation> errors; // where clang reported an error (it recovered, or the unit fails)
  std::vector<SourceLocation> misparsed; // those of errors that are the parser's own: the text is not what it expected
  bool fatal = false;                 // a fatal error stopped the parse: the tree is incomplete
};

// ErrorRecorder forwards every diagnostic to clang's own client and records where the errors are.
class ErrorRecorder : public DiagnosticConsumer {
public:
  // next is clang's client; owned holds it when clang handed its ownership over (else clang keeps it)
  ErrorRecorder(DiagnosticConsumer *next, std::unique_ptr<DiagnosticConsumer> owned, PPFacts &f)
      : next(next), owned(std::move(owned)), f(f) {}
  void BeginSourceFile(const LangOptions &lo, const Preprocessor *pp) override { next->BeginSourceFile(lo, pp); }
  void EndSourceFile() override { next->EndSourceFile(); }
  void finish() override { next->finish(); }
  void HandleDiagnostic(DiagnosticsEngine::Level level, const Diagnostic &info) override {
    DiagnosticConsumer::HandleDiagnostic(level, info);
    if (level >= DiagnosticsEngine::Error) f.erred = true;
    if (level >= DiagnosticsEngine::Error && info.hasSourceManager() && info.getLocation().isValid())
    {
      f.errors.push_back(info.getLocation());
      if (DiagnosticIDs::getCategoryNameFromID(DiagnosticIDs::getCategoryNumberForDiag(info.getID())) == "Parse Issue") f.misparsed.push_back(info.getLocation());
    }
    if (level == DiagnosticsEngine::Fatal) f.fatal = true;
    next->HandleDiagnostic(level, info);
  }
  DiagnosticConsumer *next;
  std::unique_ptr<DiagnosticConsumer> owned;
  PPFacts &f;
};

// Files is the files clang may read: those of the checkout, of the directory of absent includes, and of the directories
// the compiler searches by itself (the system's headers). An include can name any other file of the machine
// (#include "/etc/passwd", or a way up out of the checkout), and its text would be read into the unit: such a file is
// there, and empty. A device or a pipe is none. The checkout is a copy that holds no links.
class Files : public llvm::vfs::ProxyFileSystem {
public:
  Files(llvm::IntrusiveRefCntPtr<llvm::vfs::FileSystem> fs, std::vector<std::string> dirs) : ProxyFileSystem(std::move(fs)) {
    for (const std::string &d : dirs)
      if (llvm::sys::path::is_absolute(d)) allowed.push_back(plain(d));
  }
  bool outside(const llvm::Twine &path) const {
    std::string p = plain(path);
    for (const std::string &d : allowed)
      if (llvm::StringRef(p).startswith(d) && (p.size() == d.size() || p[d.size()] == '/')) return false;
    return true;
  }
  llvm::ErrorOr<llvm::vfs::Status> status(const llvm::Twine &path) override {
    llvm::ErrorOr<llvm::vfs::Status> st = ProxyFileSystem::status(path);
    if (!st || st->isDirectory() || !outside(path)) return st;
    if (!st->isRegularFile()) return std::make_error_code(std::errc::no_such_file_or_directory);
    return llvm::vfs::Status::copyWithNewSize(*st, 0);
  }
  llvm::ErrorOr<std::unique_ptr<llvm::vfs::File>> openFileForRead(const llvm::Twine &path) override {
    if (!outside(path)) return ProxyFileSystem::openFileForRead(path);
    llvm::ErrorOr<llvm::vfs::Status> st = status(path);
    if (!st) return st.getError();
    return std::make_unique<Empty>(*st);
  }

private:
  struct Empty : llvm::vfs::File {
    explicit Empty(llvm::vfs::Status st) : st(std::move(st)) {}
    llvm::ErrorOr<llvm::vfs::Status> status() override { return st; }
    llvm::ErrorOr<std::unique_ptr<llvm::MemoryBuffer>> getBuffer(const llvm::Twine &name, int64_t, bool, bool) override {
      return llvm::MemoryBuffer::getMemBufferCopy("", name);
    }
    std::error_code close() override { return {}; }
    llvm::vfs::Status st;
  };
  // plain is path from the root directory, its "." and ".." taken out.
  std::string plain(const llvm::Twine &path) const {
    llvm::SmallString<256> p;
    path.toVector(p);
    makeAbsolute(p);
    llvm::sys::path::remove_dots(p, true);
    return p.str().str();
  }
  std::vector<std::string> allowed;
};

// Recorder records the preprocessor's facts and lets a unit go on past an include no search directory holds.
//
// The file is in the checkout: with no compilation database the include directories are not known, so the
// directory is taken from where the checkout's own files are (FileNotFound, nearest). The rule: for an include
// written as X in a checkout file of directory P, the candidates are the checkout directories D with a file D/X;
// the one nearest P is searched from then on, where the distance is the number of directories up from P to their
// common ancestor plus the number down to D, and of two at one distance the one whose path sorts first. It reads
// the checkout's paths only, so the same checkout gives the same directory.
//
// The file is not in the checkout: nothing is built before a unit is read, so a header a build step generates
// (config.h), a dependency's header and another platform's header are all absent, and clang's own answer is a
// fatal error that loses the whole file. The include is given an empty file instead: the unit is read with what
// resolves, the include is recorded (PPFacts.absent), and every use of what the header would have declared is an
// error clang reports and recovers from, which the index records as not known. No declaration is invented.
class Recorder : public PPCallbacks {
public:
  Recorder(PPFacts &f, Preprocessor &pp, std::string root, std::string stub, llvm::IntrusiveRefCntPtr<Files> disk)
      : f(f), pp(pp), root(std::move(root)), stub(std::move(stub)), disk(std::move(disk)) {}
  void SourceRangeSkipped(SourceRange r, SourceLocation) override { f.skipped.push_back(r); }
  void FileChanged(SourceLocation loc, FileChangeReason reason, SrcMgr::CharacteristicKind, FileID) override {
    if (reason == EnterFile) f.entered.push_back(loc);
  }

  // FileNotFound answers an include no search directory holds with a directory clang then adds to its search path:
  // the nearest checkout directory holding the file, else a fresh directory (under stub) holding one empty file
  // of that name. The directory is new each time: clang remembers the paths it failed to open, and a directory
  // already searched would be remembered as lacking the file.
  //
  // A name that leaves its directory (#include "../gen/x.c", a file a build step would write beside the sources)
  // is looked up nowhere but where it says, and is given its empty file too. The directory answered is then as
  // many levels below the fresh one as the name climbs, so the name's path from it stays inside the fresh
  // directory, wherever the including file is: no file is made outside stub. An absolute name is searched in no
  // directory, so no directory can answer it: that include stays clang's fatal error and the file fails with it.
  bool FileNotFound(llvm::StringRef name, llvm::SmallVectorImpl<char> &recovery) override {
    if (stub.empty() || llvm::sys::path::is_absolute(name)) return false;
    std::vector<std::string> comps = parts(name);
    if (comps.empty()) return false;
    int depth = 0, climbs = 0; // climbs: how far above its starting directory the name's path goes
    for (const std::string &c : comps) {
      depth += c == ".." ? -1 : 1;
      if (-depth > climbs) climbs = -depth;
    }
    std::string near;
    if (climbs == 0 && nearest(name, near)) {
      // relative to the checkout's root, where the driver runs: a path under root would put the name of the
      // directory the unit was copied to into the header's __FILE__ and its diagnostics
      recovery.assign(near.begin(), near.end());
      return true;
    }
    llvm::SmallString<256> dir(stub);
    llvm::sys::path::append(dir, std::to_string(made++));
    for (int i = 0; i < climbs; i++) llvm::sys::path::append(dir, "up");
    // every directory the name's path passes through is made, so the path resolves: a .. steps to the parent
    llvm::SmallString<256> at(dir);
    if (llvm::sys::fs::create_directories(at)) return false;
    for (size_t i = 0; i + 1 < comps.size(); i++) {
      if (comps[i] == "..") llvm::sys::path::remove_filename(at);
      else llvm::sys::path::append(at, comps[i]);
      if (llvm::sys::fs::create_directories(at)) return false;
    }
    if (comps.back() == "..") return false; // a directory, no file
    llvm::sys::path::append(at, comps.back());
    std::error_code ec;
    llvm::raw_fd_ostream empty(at, ec);
    if (ec) return false;
    recovery.assign(dir.begin(), dir.end());
    return true;
  }

  // InclusionDirective records every include it runs, with the checkout file it entered; and an include that
  // resolved to one of the empty files, or to a file outside what is read (Files): the header is absent.
  void InclusionDirective(SourceLocation hash, const Token &, llvm::StringRef name, bool, CharSourceRange range, const FileEntry *file,
                          llvm::StringRef searchPath, llvm::StringRef, const Module *, SrcMgr::CharacteristicKind) override {
    bool isAbsent = file && ((!stub.empty() && file->getName().startswith(stub)) || disk->outside(file->getName()));
    std::string to;
    if (file && !isAbsent) {
      llvm::StringRef p = file->tryGetRealPathName();
      if (p.empty()) p = file->getName();
      if (p.startswith(root) && p.size() > root.size() && p[root.size()] == '/') to = p.substr(root.size() + 1).str();
    }
    f.includes.push_back({hash, range.getEnd(), name.str(), to});
    if (isAbsent) f.absent.push_back({hash, range.getEnd(), name.str()});
  }

  // nearest finds the checkout directory nearest the including file that holds a file named name (the rule above).
  bool nearest(llvm::StringRef name, std::string &dir) {
    const PreprocessorLexer *lex = pp.getCurrentFileLexer();
    const FileEntry *fe = lex ? pp.getSourceManager().getFileEntryForID(lex->getFileID()) : nullptr;
    if (!fe) return false;
    llvm::StringRef from = fe->tryGetRealPathName();
    if (from.empty()) from = fe->getName();
    if (!from.startswith(root) || from.size() <= root.size() || from[root.size()] != '/') return false; // not a checkout file
    std::vector<std::string> here = parts(llvm::sys::path::parent_path(from.substr(root.size() + 1)));
    std::string want = name.str(); // as written, with ./ dropped
    while (llvm::StringRef(want).startswith("./")) want = want.substr(2);
    if (!indexed) index();
    auto it = files.find(llvm::sys::path::filename(want).str());
    if (it == files.end()) return false;
    bool found = false;
    size_t best = 0;
    for (const std::string &p : it->second) { // every checkout file of that base name, in path order
      llvm::StringRef path(p);
      if (path != want && !(path.endswith(want) && path[path.size() - want.size() - 1] == '/')) continue;
      std::string d = path == want ? "." : p.substr(0, p.size() - want.size() - 1);
      std::vector<std::string> there = d == "." ? std::vector<std::string>() : parts(d);
      size_t common = 0;
      while (common < here.size() && common < there.size() && here[common] == there[common]) common++;
      size_t dist = here.size() - common + there.size() - common;
      if (!found || dist < best) found = true, best = dist, dir = d;
    }
    return found;
  }

  static std::vector<std::string> parts(llvm::StringRef dir) {
    std::vector<std::string> out;
    for (auto it = llvm::sys::path::begin(dir), e = llvm::sys::path::end(dir); it != e; ++it)
      if (*it != ".") out.push_back(it->str());
    return out;
  }

  // index lists the checkout's files by base name, each list in path order.
  void index() {
    indexed = true;
    std::error_code ec;
    for (llvm::sys::fs::recursive_directory_iterator it(root, ec), e; it != e && !ec; it.increment(ec)) {
      if (it->type() != llvm::sys::fs::file_type::regular_file) continue;
      llvm::StringRef p(it->path());
      files[llvm::sys::path::filename(p).str()].push_back(p.substr(root.size() + 1).str());
    }
    for (auto &kv : files) std::sort(kv.second.begin(), kv.second.end());
  }

  PPFacts &f;
  Preprocessor &pp;
  std::string root; // the checkout
  std::string stub; // the directory the empty files are made under ("": an include that is not found is fatal)
  llvm::IntrusiveRefCntPtr<Files> disk;
  unsigned made = 0;
  bool indexed = false;
  std::map<std::string, std::vector<std::string>> files; // the checkout's files by base name
};

// Unlisted finds the variables of an enclosing function that a lambda's body names and clang lists as no capture
// of the lambda (each once, at its first reference). There are two ways to one: inside a template clang leaves the
// captures a capture default makes to each instantiation, so the lambda of the template itself lists none; and a
// constant may be named without being captured anywhere ([basic.def.odr]: its value is read, the variable is not
// odr-used).
class Unlisted : public RecursiveASTVisitor<Unlisted> {
public:
  Unlisted(const CXXMethodDecl *op, const LambdaExpr *x, const FunctionDecl *frame) : op(op), frame(frame) {
    for (const LambdaCapture &c : x->captures())
      if (c.capturesVariable()) seen.insert(c.getCapturedVar());
  }
  bool VisitDeclRefExpr(DeclRefExpr *e) {
    const auto *vd = dyn_cast<VarDecl>(e->getDecl());
    if (!vd || !vd->isLocalVarDeclOrParm() || vd->isStaticLocal()) return true;
    if (op->Encloses(vd->getDeclContext())) return true; // the lambda's own (a nested lambda's too)
    if (frame && !frame->Encloses(vd->getDeclContext())) return true; // beyond a local class: no capture reaches it
    if (seen.insert(vd).second) refs.push_back(e);
    return true;
  }
  const CXXMethodDecl *op;
  const FunctionDecl *frame; // the function or member the lambda is written in (Emitter::frame)
  llvm::DenseSet<const ValueDecl *> seen;
  std::vector<const DeclRefExpr *> refs;
};

// StandIns gives a C unit a declaration for each name nothing declares, where the parser looks one up: an absent header
// declares it. Without one clang drops the whole statement around the name (a loop with its body, a return), or takes
// the rest of a declaration for something else. The declaration is a stand-in: whatever is said of the name, or worked
// out from it, is written as not known (Emitter::made). The text tells whether the name is a type: one before another
// name or a run of * and a name, where a declaration can stand; every other name is a value, a constant where the
// language asks for one. A name before ( is left alone: C declares a function by its call.
class StandIns : public ExternalSemaSource {
public:
  // standardStream reports a name that is the C library's in every program (C11 7.21.1), whether <stdio.h> was found or not.
  static bool standardStream(StringRef name) { return name == "stdin" || name == "stdout" || name == "stderr"; }
  StandIns(ASTContext &ctx, Preprocessor &pp, const PPFacts &f, llvm::DenseSet<const Decl *> &made) : ctx(ctx), pp(pp), f(f), made(made) {}
  bool LookupUnqualified(LookupResult &r, Scope *sc) override {
    IdentifierInfo *ii = r.getLookupName().getAsIdentifierInfo();
    if (!ii || r.getLookupKind() != Sema::LookupOrdinaryName || r.isForRedeclaration() || r.getNameLoc().isInvalid()) return false;
    SourceLocation at = r.getNameLoc();
    auto b = f.before.find(at.getRawEncoding());
    if (b == f.before.end()) return false; // a name clang made itself
    const bool body = sc && sc->getFnParent() != nullptr, params = sc && sc->isFunctionPrototypeScope();
    NamedDecl *d = nullptr;
    switch (reads(at, b->second, body, params)) {
    case Neither: return false;
    case Type: d = type(ii, at); break;
    case Value: d = body && b->second != tok::kw_case ? variable(ii, at) : constant(ii, at); break;
    }
    r.addDecl(d);
    r.resolveKind();
    return true;
  }

private:
  enum Read { Neither, Type, Value };

  // starts reports a token a declaration may follow.
  static bool starts(tok::TokenKind k) {
    switch (k) {
    case tok::semi: case tok::l_brace: case tok::r_brace: case tok::colon: case tok::eof: case tok::unknown:
    case tok::kw_static: case tok::kw_extern: case tok::kw_const: case tok::kw_volatile: case tok::kw_inline:
    case tok::kw_register: case tok::kw_typedef: case tok::kw_restrict: case tok::kw___extension__: case tok::kw__Thread_local:
    case tok::kw__Atomic: case tok::kw___thread:
      return true;
    default: return false;
    }
  }

  // reads is what the name at at, after a token of kind prev, stands for by the text around it.
  Read reads(SourceLocation at, tok::TokenKind prev, bool body, bool params) {
    SourceManager &sm = ctx.getSourceManager();
    SourceLocation sp = sm.getSpellingLoc(at);
    std::pair<FileID, unsigned> loc = sm.getDecomposedLoc(sp);
    bool bad = false;
    StringRef buf = sm.getBufferData(loc.first, &bad);
    if (bad) return Neither;
    Lexer lx(sm.getLocForStartOfFile(loc.first), ctx.getLangOpts(), buf.begin(), buf.begin() + loc.second, buf.end());
    Token t;
    lx.LexFromRawLexer(t); // the name itself
    auto next = [&] { lx.LexFromRawLexer(t); return t.getKind(); };
    auto name = [&] { // an identifier that is no keyword
      return t.is(tok::raw_identifier) && pp.getIdentifierTable().get(t.getRawIdentifier()).getTokenID() == tok::identifier;
    };
    auto qualifier = [&] { return t.is(tok::raw_identifier) && (t.getRawIdentifier() == "const" || t.getRawIdentifier() == "volatile" || t.getRawIdentifier() == "restrict"); };
    next();
    if (t.is(tok::l_paren)) return Neither;
    if (name()) { // two names in a row are a declaration; in a body, one before a call is a macro's word (CHECK write(fd);)
      if (!body) return Type;
      next();
      return t.is(tok::l_paren) ? Neither : Type;
    }
    const bool declares = starts(prev) || (params && (prev == tok::l_paren || prev == tok::comma)) || (!body && !params && prev == tok::r_paren);
    if (qualifier()) return declares || prev == tok::l_paren ? Type : Neither;
    if (t.is(tok::star)) {
      while (t.is(tok::star) || qualifier()) next();
      if (t.is(tok::r_paren)) return prev == tok::l_paren || declares ? Type : Neither; // a cast, a parameter without a name
      if (declares && (name() || t.is(tok::comma))) return Type;
      return body && !declares ? Value : Neither;
    }
    if (params && (prev == tok::l_paren || prev == tok::comma) && t.isOneOf(tok::comma, tok::r_paren)) {
      // f(a, b): the types of a declaration's parameters, or the names of an old definition's
      for (int depth = 1; t.isNot(tok::eof); next()) {
        if (t.is(tok::l_paren)) depth++;
        if (t.is(tok::r_paren) && --depth == 0) break;
      }
      next();
      return t.isOneOf(tok::semi, tok::comma) ? Type : Neither;
    }
    if (params) return Neither;
    if (prev == tok::l_paren && t.is(tok::r_paren)) { // (x) y: a cast
      next();
      if (name() || t.isOneOf(tok::numeric_constant, tok::string_literal, tok::char_constant)) return Type;
    }
    if (!body && starts(prev) && t.isOneOf(tok::raw_identifier, tok::semi, tok::eof)) return Neither; // a word before a declaration's own type: a macro
    return Value;
  }

  NamedDecl *type(IdentifierInfo *ii, SourceLocation at) {
    NamedDecl *&d = types[ii];
    if (!d) {
      d = TypedefDecl::Create(ctx, ctx.getTranslationUnitDecl(), at, at, ii, ctx.getTrivialTypeSourceInfo(ctx.IntTy, at));
      made.insert(d);
    }
    return d;
  }
  NamedDecl *variable(IdentifierInfo *ii, SourceLocation at) {
    NamedDecl *&d = vars[ii];
    if (!d) {
      QualType t = standardStream(ii->getName()) ? ctx.VoidPtrTy : QualType(ctx.IntTy);
      d = VarDecl::Create(ctx, ctx.getTranslationUnitDecl(), at, at, ii, t, ctx.getTrivialTypeSourceInfo(t, at), SC_Extern);
      made.insert(d);
    }
    return d;
  }
  // constant is an enumerator, whose value is one no program gives, each its own: two labels of a switch differ.
  NamedDecl *constant(IdentifierInfo *ii, SourceLocation at) {
    NamedDecl *&d = constants[ii];
    if (!d) {
      if (!in) {
        in = EnumDecl::Create(ctx, ctx.getTranslationUnitDecl(), at, at, nullptr, nullptr, false, false, false);
        in->setIntegerType(ctx.UnsignedIntTy);
      }
      llvm::APSInt v(llvm::APInt(ctx.getIntWidth(ctx.IntTy), madeValue + constants.size()), false);
      d = EnumConstantDecl::Create(ctx, in, at, ii, ctx.IntTy, nullptr, v);
      made.insert(d);
    }
    return d;
  }

public:
  static constexpr uint64_t madeValue = 0x50000000; // the first of the constants' values

private:
  ASTContext &ctx;
  Preprocessor &pp;
  const PPFacts &f;
  llvm::DenseSet<const Decl *> &made;
  llvm::DenseMap<const IdentifierInfo *, NamedDecl *> types, vars, constants;
  EnumDecl *in = nullptr;
};

class Emitter {
public:
  Emitter(ASTContext &ctx, Preprocessor &pp, std::string root)
      : ctx(ctx), sm(ctx.getSourceManager()), pp(pp), root(std::move(root)), qp(ctx.getPrintingPolicy()), tp(LangOptions()) {
    qp.SuppressInlineNamespace = tp.SuppressInlineNamespace = false;
    inlineNamespaces(ctx.getTranslationUnitDecl());
    // the longest first: a nested inline namespace is removed before the one it is in
    std::sort(inl.begin(), inl.end(), [](const auto &a, const auto &b) { return a.first.size() > b.first.size() || (a.first.size() == b.first.size() && a.first < b.first); });
  }

  // Names are printed with every inline namespace removed, in every translation unit. clang omits an inline
  // namespace from a printed name only where the name is unambiguous without it, which depends on what the unit
  // includes: a function of nlohmann::json_abi_v3_12_0 is nlohmann::operator== in a unit that reads only that copy of
  // the library and nlohmann::json_abi_v3_12_0::operator== in one that also reads a vendored older copy (its own inline
  // namespace, its own operator==). One function under two names was declared twice, and the overload ordinals of
  // the two names overwrote each other. The names are printed with every inline namespace written (one form in every
  // unit), then each inline namespace of the unit is removed (plain): the form clang prints wherever the name is
  // unambiguous, so no name read that way changes. An overload is told apart by its USR, which keeps them.
  void inlineNamespaces(const DeclContext *dc) {
    for (const Decl *d : dc->decls()) {
      if (const auto *ns = dyn_cast<NamespaceDecl>(d)) {
        if (ns->isInline() && !ns->isAnonymousNamespace()) {
          std::string out;
          llvm::raw_string_ostream o(out);
          ns->printQualifiedName(o, qp);
          std::string seg = ns->getNameAsString() + "::";
          std::pair<std::string, size_t> p{o.str() + "::", seg.size()};
          if (std::find(inl.begin(), inl.end(), p) == inl.end()) inl.push_back(p);
        }
        inlineNamespaces(ns);
      } else if (isa<LinkageSpecDecl>(d) || isa<ExportDecl>(d)) {
        inlineNamespaces(cast<DeclContext>(d));
      }
    }
  }

  // plain is s, a name or type printed with every inline namespace written, with the unit's inline namespaces removed:
  // each written as its full name (std::__cxx11::) at the start of a name (not after a letter, digit, _ or :).
  std::string plain(std::string s) const {
    if (inl.empty() || s.find("::") == std::string::npos) return s;
    for (const auto &[pat, seg] : inl) {
      for (size_t at = s.find(pat); at != std::string::npos; at = s.find(pat, at)) {
        char before = at ? s[at - 1] : ' ';
        if (isalnum(static_cast<unsigned char>(before)) || before == '_' || before == ':') {
          at++;
          continue;
        }
        s.erase(at + pat.size() - seg, seg);
      }
    }
    return s;
  }

  // qname is a declaration's qualified name (plain).
  std::string qname(const NamedDecl *nd) const {
    std::string out;
    llvm::raw_string_ostream o(out);
    nd->printQualifiedName(o, qp);
    return plain(o.str());
  }

  // typeName is a type as written in a signature (plain), printed as QualType::getAsString prints it.
  std::string typeName(QualType q) const { return plain(q.getAsString(tp)); }

  // paramType is a parameter's type in a signature: its canonical type, or, for a parameter clang found invalid (its
  // type names what no header of the build declares: clang types it int), the type as the source spells it, marked
  // unresolved. As int, two overloads of unknown parameter types were one signature (workerd's SpanLinks(kj::Array<…>)
  // and SpanLinks(rpc::Trace::SpanLinks::Reader): one key, and none of the unit's callables was linked); spelled, a
  // declaration and its definition elsewhere still agree.
  std::string paramType(const ParmVarDecl *p) const {
    if (!p->isInvalidDecl()) return typeName(p->getType().getCanonicalType());
    // an invalid parameter's type has no source range of its own: the parameter's words before its name (all of them
    // for one without a name)
    SourceLocation b = sm.getExpansionLoc(p->getBeginLoc());
    CharSourceRange cr = p->getDeclName() ? CharSourceRange::getCharRange(b, sm.getExpansionLoc(p->getLocation()))
                                          : CharSourceRange::getTokenRange(b, sm.getExpansionLoc(p->getEndLoc()));
    std::string text = Lexer::getSourceText(cr, sm, ctx.getLangOpts()).str();
    std::string out;
    for (char ch : text) { // one spelling however the source spaces it
      if (isspace(static_cast<unsigned char>(ch))) {
        if (!out.empty() && out.back() != ' ') out += ' ';
        continue;
      }
      out += ch;
    }
    while (!out.empty() && out.back() == ' ') out.pop_back();
    return "unresolved " + out;
  }

  // macro writes the macro whose expansion wrote loc (the outermost, as written in the source) and the file that
  // defines it (checkout-relative, or the path a system header has).
  void macro(llvm::raw_ostream &os, SourceLocation loc) {
    if (!loc.isMacroID()) return;
    SourceLocation e = sm.getExpansionLoc(loc);
    unsigned len = Lexer::MeasureTokenLength(e, sm, ctx.getLangOpts());
    std::string name(sm.getCharacterData(e), len);
    os << ",\"macro\":";
    str(os, name);
    IdentifierInfo *ii = pp.getIdentifierInfo(name);
    const MacroInfo *mi = ii ? pp.getMacroDefinitionAtLoc(ii, e).getMacroInfo() : nullptr;
    if (!mi) return;
    std::string f = file(mi->getDefinitionLoc());
    if (f.empty()) f = sm.getFilename(sm.getSpellingLoc(mi->getDefinitionLoc())).str();
    os << ",\"macrofile\":";
    str(os, f);
  }

  // directive is the text of the line loc starts (a preprocessor directive), without its line end.
  std::string directive(SourceLocation loc) {
    bool bad = false;
    const char *p = sm.getCharacterData(loc, &bad);
    if (bad || !p) return "";
    std::string out;
    for (; *p && *p != '\n' && *p != '\r' && out.size() < 200; p++) out += *p;
    return out;
  }

  // pp writes the skipped arms of checkout files and the checkout files the translation unit entered.
  void ppFacts(llvm::raw_ostream &os, const PPFacts &f) {
    os << ",\"skipped\":[";
    bool first = true;
    for (const SourceRange &r : f.skipped) {
      std::string fl = file(r.getBegin());
      if (fl.empty()) continue;
      if (!first) os << ",";
      first = false;
      os << "{\"file\":";
      str(os, fl);
      os << ",\"s\":" << off(r.getBegin()) << ",\"e\":" << off(r.getEnd()) << ",\"cond\":";
      str(os, directive(r.getBegin()));
      os << "}";
    }
    os << "],\"errors\":[";
    first = true;
    for (SourceLocation l : f.errors) {
      std::string fl = file(l);
      if (fl.empty()) continue;
      if (!first) os << ",";
      first = false;
      os << "{\"file\":";
      str(os, fl);
      os << ",\"s\":" << off(l) << "}";
    }
    os << "],\"includes\":[";
    first = true;
    for (const Include &i : f.includes) { // an include a file outside the checkout writes is none of the checkout's
      std::string fl = file(i.hash);
      if (fl.empty()) continue;
      if (!first) os << ",";
      first = false;
      os << "{\"file\":";
      str(os, fl);
      os << ",\"s\":" << off(i.hash) << ",\"e\":" << off(i.end) << ",\"name\":";
      str(os, i.name);
      os << ",\"to\":";
      str(os, i.to);
      os << "}";
    }
    os << "],\"absent\":[";
    first = true;
    for (const Absent &a : f.absent) { // an include written outside the checkout (a system header's) has no file
      if (!first) os << ",";
      first = false;
      os << "{\"file\":";
      str(os, file(a.hash));
      os << ",\"s\":" << off(a.hash) << ",\"e\":" << off(a.end) << ",\"name\":";
      str(os, a.name);
      os << "}";
    }
    os << "]";
    if (f.fatal) os << ",\"fatal\":true";
    os << ",\"files\":[";
    std::set<std::string> seen;
    first = true;
    for (SourceLocation l : f.entered) {
      std::string fl = file(l);
      if (fl.empty() || !seen.insert(fl).second) continue;
      if (!first) os << ",";
      first = false;
      str(os, fl);
    }
    os << "]";
  }

  // swallowed writes the runs of a C unit's checkout files that are in no declaration and hold a body: a function whose
  // head clang could not read is no declaration, and its body is skipped.
  void swallowed(llvm::raw_ostream &os, const PPFacts &f) {
    os << ",\"swallowed\":[";
    bool first = true;
    if (!whole() && f.erred)
      for (const auto &kv : f.tokens) {
        std::string fl = kv.second.empty() ? "" : file(sm.getLocForStartOfFile(kv.first));
        if (fl.empty() || !errored(kv.first, 0, ~0u)) continue;
        std::vector<Span> has;
        Span at;
        for (const Decl *d : ctx.getTranslationUnitDecl()->decls())
          if (!made.count(d) && span(d->getSourceRange(), kv.first, at)) has.push_back(at);
        for (const Span &run : lostRuns(kv.first, 0, ~0u, has)) {
          auto t = std::lower_bound(kv.second.begin(), kv.second.end(), run.first, [](const Tok &x, unsigned o) { return x.off < o; });
          bool body = false;
          for (; t != kv.second.end() && t->off < run.second; ++t) body = body || (t->kind == tok::l_brace && t != kv.second.begin() && (t - 1)->kind == tok::r_paren);
          if (!body) continue;
          if (!first) os << ",";
          first = false;
          os << "{\"file\":";
          str(os, fl);
          os << ",\"text\":";
          lostStmt(os, kv.first, run);
          os << "}";
        }
      }
    os << "]";
  }

  // expansion writes, for a node whose own token (at loc) a macro's definition spells, the macro that wrote it: its
  // name, the checkout-relative file of the definition ("" outside the checkout), the token's offset and line there,
  // and which expansion of the declaration being written it belongs to (its expansions numbered in the order first
  // met, so a declaration's bytes do not depend on the unit). A token a macro invocation passes as an argument is
  // where its argument was written: in the file (no macro wrote it), or in another macro's definition.
  void expansion(llvm::raw_ostream &os, SourceLocation loc) {
    while (loc.isMacroID() && sm.isMacroArgExpansion(loc)) loc = sm.getImmediateSpellingLoc(loc);
    if (!loc.isMacroID()) return;
    llvm::StringRef name = Lexer::getImmediateMacroName(loc, sm, ctx.getLangOpts());
    SourceLocation sp = sm.getSpellingLoc(loc);
    unsigned id = sm.getFileID(loc).getHashValue();
    auto it = expansionIds.find(id);
    if (it == expansionIds.end()) it = expansionIds.emplace(id, expansionIds.size()).first;
    std::string f = fileOf(sp);
    os << ",\"mx\":{\"m\":";
    str(os, name);
    os << ",\"f\":";
    str(os, f);
    if (!f.empty()) os << ",\"at\":" << sm.getDecomposedLoc(sp).second << ",\"ln\":" << sm.getSpellingLineNumber(sp);
    os << ",\"i\":" << it->second << "}";
  }

  // expansionIds numbers the expansions met in the declaration being written (Visitor::sep starts each anew).
  std::map<unsigned, unsigned> expansionIds;

  // file is the checkout-relative path of loc's expansion file, or "" outside the checkout.
  std::string file(SourceLocation loc) {
    if (loc.isInvalid()) return "";
    return fileOf(sm.getExpansionLoc(loc));
  }

  // fileOf is the checkout-relative path of the file holding file location e, or "" outside the checkout.
  std::string fileOf(SourceLocation e) {
    if (sm.isInSystemHeader(e)) return "";
    const FileEntry *fe = sm.getFileEntryForID(sm.getFileID(e));
    if (!fe) return "";
    llvm::StringRef name = fe->tryGetRealPathName();
    if (name.empty()) name = fe->getName();
    if (!name.startswith(root) || name.size() <= root.size() || name[root.size()] != '/') return "";
    return name.substr(root.size() + 1).str();
  }

  unsigned off(SourceLocation loc) { return sm.getDecomposedExpansionLoc(loc).second; }

  // emitting are the functions whose declarations are being written, innermost last. frame is the innermost that
  // is no lambda's call operator: the function or member whose locals the code being written may capture or name.
  // A variable of a function beyond it (the function a local class is declared in) is foreign there: a member of
  // the class may name it only where it is not odr-used, as a constant ([class.local]), and no closure holds it.
  std::vector<const FunctionDecl *> emitting;
  const FunctionDecl *frame() {
    for (auto it = emitting.rbegin(); it != emitting.rend(); ++it) {
      const auto *md = dyn_cast<CXXMethodDecl>(*it);
      if (!md || !md->getParent()->isLambda()) return *it;
    }
    return nullptr;
  }
  bool foreign(const Decl *d) {
    const auto *vd = dyn_cast<VarDecl>(d);
    const FunctionDecl *f = frame();
    return vd && f && vd->isLocalVarDeclOrParm() && !vd->isStaticLocal() && !f->Encloses(vd->getDeclContext());
  }

  // localId is a local variable's identity in its function: its name's offset, or, for a name a macro expansion
  // writes (every token of one has the expansion's offset), a hash of the expansion's offset, the token's spelling
  // offset and its spelling file, with the high bit set (no file offset has it). A collision fails the unit.
  unsigned localId(SourceLocation loc) {
    if (!loc.isMacroID()) return off(loc);
    std::pair<FileID, unsigned> sp = sm.getDecomposedSpellingLoc(loc);
    (void)sp.first;
    std::string key = std::to_string(off(loc)) + "/" + std::to_string(sp.second) + "/" + sm.getBufferName(sm.getSpellingLoc(loc)).str();
    uint64_t h = 1469598103934665603ull;
    for (unsigned char ch : key) h = (h ^ ch) * 1099511628211ull;
    unsigned id = 0x80000000u | unsigned(h & 0x7fffffffu);
    auto it = macroLocals.find(id);
    if (it != macroLocals.end() && it->second != key) llvm::report_fatal_error("okemit: two macro-written locals share id " + llvm::Twine(id));
    macroLocals[id] = key;
    return id;
  }
  std::map<unsigned, std::string> macroLocals;

  // What clang does with a declaration it finds invalid (an unknown type name, a member of an incomplete type) is
  // not what the source says, and it says so once, at the declaration. After that:
  //  - a statement that names an invalid variable, function or enumerator is dropped from the tree without a node
  //    or a diagnostic (gvar = 3; leaves nothing, int r = gfun(x); leaves r with no initialiser);
  //  - an access of an invalid member, and an initialiser of an object of an invalid record, stay in the tree under
  //    a RecoveryExpr: the tree is whole, and the node says where the unread part is;
  //  - a declaration whose type is written through an invalid typedef is built on clang's stand-in for it (int),
  //    and the size and member offsets of an invalid record are computed on such stand-ins.
  // The index must state none of it. unknown holds the names of the first kind (Names): a body or initialiser whose
  // tokens hold one is written "badref" and not translated. The test is by name, not by binding, so a local that
  // shares a name marks its function too, which leaves that body open, never wrong. The second kind needs no test:
  // the adapter reads a RecoveryExpr as a value not known. guessed finds the third kind from the type itself: such a
  // declaration is written "invalid" (its type is not known), such a body "badref"; a sizeof or offsetof of an
  // invalid record is written "invalid", with no value (invalidRecord).
  llvm::DenseSet<const IdentifierInfo *> unknown;
  const PPFacts *facts = nullptr;
  llvm::DenseMap<const Type *, bool> guesses;
  llvm::DenseSet<const Decl *> made; // the declarations that stand in for names nothing declares (StandIns)

  // standIn reports a value worked out from a stand-in or from a type that is not known: an expression naming one, a
  // size of one.
  bool standIn(const Stmt *s) {
    if (!s || made.empty()) return false;
    if (const auto *e = dyn_cast<DeclRefExpr>(s))
      if (made.count(e->getDecl())) return true;
    if (const auto *e = dyn_cast<UnaryExprOrTypeTraitExpr>(s))
      if (unsized(e->getTypeOfArgument())) return true;
    if (const auto *e = dyn_cast<OffsetOfExpr>(s))
      if (unsized(e->getTypeSourceInfo()->getType())) return true;
    for (const Stmt *c : s->children())
      if (standIn(c)) return true;
    return false;
  }

  // unsized reports a type whose size is worked out from one that is not known: such a type itself (not a pointer to
  // it), an array of it, or a record with a member of it.
  bool unsized(QualType q, unsigned depth = 0) {
    if (q.isNull() || made.empty() || depth > 64 || q->isDependentType()) return false;
    if (q->isPointerType() || q->isFunctionType()) return false;
    if (const auto *at = dyn_cast_or_null<ConstantArrayType>(q->getAsArrayTypeUnsafe()); at && at->getSize().getLimitedValue() >= StandIns::madeValue / 64) return true;
    if (const ArrayType *at = q->getAsArrayTypeUnsafe()) return unsized(at->getElementType(), depth + 1);
    if (const RecordDecl *rd = q->getAsRecordDecl()) {
      auto it = unsizedRecords.find(rd);
      if (it != unsizedRecords.end()) return it->second;
      bool u = false;
      for (const FieldDecl *fd : rd->fields()) u = u || unsized(fd->getType(), depth + 1) || (fd->isBitField() && standIn(fd->getBitWidth()));
      return unsizedRecords[rd] = u;
    }
    return guessed(q);
  }
  llvm::DenseMap<const RecordDecl *, bool> unsizedRecords;

  // whole is false in C: there a function's body is written with what clang could read of it, each part it could not is
  // written as lost, and nothing else of the body is given up. In C++ a body with an error is given up as a whole
  // (badRef, and the errors' places).
  bool whole() const { return ctx.getLangOpts().CPlusPlus; }

  // errored reports an error clang gave in [from, to) of file.
  bool errored(FileID file, unsigned from, unsigned to) {
    if (!erredBuilt) {
      erredBuilt = true;
      if (facts)
        for (SourceLocation l : facts->errors) {
          std::pair<FileID, unsigned> at = sm.getDecomposedExpansionLoc(l);
          erredAt[at.first].push_back(at.second);
        }
      for (auto &kv : erredAt) std::sort(kv.second.begin(), kv.second.end());
    }
    auto it = erredAt.find(file);
    if (it == erredAt.end()) return false;
    auto at = std::lower_bound(it->second.begin(), it->second.end(), from);
    return at != it->second.end() && *at < to;
  }
  std::map<FileID, std::vector<unsigned>> erredAt;

  // misparsed is the place of a parser's error in [from, to] of file, or to + 1.
  unsigned misparsed(FileID file, unsigned from, unsigned to) {
    unsigned at = to + 1;
    for (SourceLocation l : facts->misparsed) {
      std::pair<FileID, unsigned> x = sm.getDecomposedExpansionLoc(l);
      if (x.first == file && x.second >= from && x.second < at) at = x.second;
    }
    return at;
  }
  bool erredBuilt = false;

  // torn reports that the function being written has a part clang lost: an error in it, or a name of an invalid
  // declaration, whose statement clang drops without a word. locals are the variables a name means where the writing is, by
  // name: a block's end takes its own away.
  bool torn = false;
  llvm::DenseMap<const IdentifierInfo *, const VarDecl *> locals;
  std::set<const LabelDecl *> labels, jumps;

  // notRead counts what was written as not known or lost, and a C++ body or initialiser that is given up as more than
  // any other; a declaration states how much of it that is ("unread"): of two units that read one declaration, the one
  // that read more of it is believed.
  unsigned notRead = 0;
  static constexpr unsigned givenUp = 1u << 20;
  void unread(llvm::raw_ostream &os, unsigned before) {
    if (notRead != before) os << ",\"unread\":" << notRead - before;
  }
  void giveUp(const Stmt *s) {
    if (!whole() || !s || !facts || !facts->erred) return;
    std::pair<FileID, unsigned> from = sm.getDecomposedExpansionLoc(s->getBeginLoc());
    if (badRef || errored(from.first, from.second, endOff(s->getEndLoc()))) notRead += givenUp;
  }

  void visible(const VarDecl *vd) {
    if (torn && vd->getIdentifier()) locals[vd->getIdentifier()] = vd;
  }

  typedef std::pair<unsigned, unsigned> Span;
  bool span(SourceRange r, FileID file, Span &out) {
    std::pair<FileID, unsigned> b = sm.getDecomposedExpansionLoc(r.getBegin());
    if (r.isInvalid() || b.first != file || sm.getDecomposedExpansionLoc(r.getEnd()).first != file) return false;
    out = {b.second, std::max(b.second, endOff(r.getEnd()))};
    return true;
  }

  // lostRuns are the runs of tokens in [from, to) of file that no span of has covers and that say something: a name, or
  // an error's place. has need not be sorted.
  std::vector<Span> lostRuns(FileID file, unsigned from, unsigned to, std::vector<Span> has) {
    std::vector<Span> out;
    auto it = facts->tokens.find(file);
    if (it == facts->tokens.end()) return out;
    std::sort(has.begin(), has.end());
    const std::vector<Tok> &v = it->second;
    auto t = std::lower_bound(v.begin(), v.end(), from, [](const Tok &x, unsigned o) { return x.off < o; });
    size_t h = 0;
    unsigned reach = 0;
    bool open = false, says = false;
    Span run;
    auto close = [&] {
      if (open && (says || errored(file, run.first, run.second))) out.push_back(run);
      open = says = false;
    };
    for (; t != v.end() && t->off < to; ++t) {
      for (; h < has.size() && has[h].first <= t->off; h++) {
        if (has[h].second > reach) reach = has[h].second;
        close();
      }
      if (t->off < reach) {
        close();
        continue;
      }
      if (!open) {
        if (t->kind == tok::semi || t->kind == tok::r_brace || t->kind == tok::l_brace) continue;
        open = true;
        run.first = t->off;
      }
      run.second = endOff(sm.getComposedLoc(file, t->off));
      says = says || t->kind == tok::identifier;
    }
    close();
    return out;
  }

  // lost writes what the tokens of runs name: each function and variable, as a node naming it ("lost"), a variable they
  // may set with "sets", and each member's name ("members"). "calls" says that they hold a call, "through" that one is
  // of a member, which no function's name tells.
  void lost(llvm::raw_ostream &os, FileID file, const std::vector<Span> &runs) {
    const std::vector<Tok> &v = facts->tokens.at(file);
    notRead += runs.size();
    os << ",\"lost\":[";
    bool first = true, calls = false, through = false;
    std::set<const Decl *> done;
    std::set<std::string> members;
    for (const Span &run : runs)
    for (auto t = std::lower_bound(v.begin(), v.end(), run.first, [](const Tok &x, unsigned o) { return x.off < o; }); t != v.end() && t->off < run.second; ++t) {
      calls = calls || t->kind == tok::l_paren;
      if (t->kind != tok::identifier) continue;
      tok::TokenKind prev = t == v.begin() ? tok::unknown : (t - 1)->kind, next = t + 1 == v.end() ? tok::unknown : (t + 1)->kind;
      if (prev == tok::period || prev == tok::arrow) {
        members.insert(t->name->getName().str());
        through = through || next == tok::l_paren;
        continue;
      }
      std::vector<const ValueDecl *> named;
      auto in = locals.find(t->name);
      if (in != locals.end()) named.push_back(in->second);
      else
        for (const NamedDecl *d : ctx.getTranslationUnitDecl()->lookup(DeclarationName(t->name)))
          if (const auto *vd = dyn_cast<ValueDecl>(d); vd && !vd->isImplicit() && (isa<FunctionDecl>(vd) || isa<VarDecl>(vd))) named.push_back(vd);
      bool sets = prev == tok::amp || prev == tok::plusplus || prev == tok::minusminus || next == tok::plusplus || next == tok::minusminus ||
                  next == tok::equal || next == tok::plusequal || next == tok::minusequal || next == tok::starequal || next == tok::slashequal ||
                  next == tok::percentequal || next == tok::ampequal || next == tok::pipeequal || next == tok::caretequal ||
                  next == tok::lesslessequal || next == tok::greatergreaterequal;
      for (const ValueDecl *d : named) {
        if (made.count(d) || (!done.insert(d).second && !sets)) continue;
        if (!first) os << ",";
        first = false;
        os << "{\"c\":\"DeclRefExpr\",\"s\":" << t->off << ",\"e\":" << endOff(sm.getComposedLoc(file, t->off));
        type(os, "t", d->getType());
        ref(os, "ref", d);
        if (sets && isa<VarDecl>(d)) os << ",\"sets\":true";
        os << "}";
      }
    }
    os << "],\"members\":[";
    first = true;
    for (const std::string &m : members) {
      if (!first) os << ",";
      first = false;
      str(os, m);
    }
    os << "]";
    if (calls) os << ",\"calls\":true";
    if (through) os << ",\"through\":true";
  }

  // lostStmt writes run as a statement clang lost.
  void lostStmt(llvm::raw_ostream &os, FileID file, Span run) {
    os << "{\"c\":\"Lost\",\"s\":" << run.first << ",\"e\":" << run.second;
    lost(os, file, {run});
    os << "}";
  }

  // lostBeside writes what clang lost of statement s beside its parts has: a part of it that is not read (the branch of
  // an if clang put nothing in the place of).
  void lostBeside(llvm::raw_ostream &os, const Stmt *s, std::vector<SourceRange> parts) {
    if (!torn) return;
    FileID file = sm.getDecomposedExpansionLoc(s->getBeginLoc()).first;
    Span all, at;
    std::vector<Span> has;
    if (!span(s->getSourceRange(), file, all)) return;
    for (const Stmt *c : s->children())
      if (c) parts.push_back(c->getSourceRange());
    for (SourceRange r : parts)
      if (span(r, file, at)) has.push_back(at);
    std::vector<Span> runs = lostRuns(file, all.first, all.second, has);
    if (!runs.empty()) lost(os, file, runs);
  }

  // statements writes the statements of block s, and between them what clang lost there.
  void statements(llvm::raw_ostream &os, const CompoundStmt *s) {
    const auto outer = locals;
    FileID file = sm.getDecomposedExpansionLoc(s->getBeginLoc()).first;
    std::vector<Span> has;
    std::vector<std::pair<Span, const Stmt *>> kids;
    Span all;
    bool placed = span(s->getSourceRange(), file, all);
    for (const Stmt *c : s->body()) {
      Span at{0, 0};
      if (c && !span(c->getSourceRange(), file, at)) placed = false;
      has.push_back(at);
      kids.push_back({at, c});
    }
    std::vector<Span> runs;
    if (placed) runs = lostRuns(file, all.first, all.second, has);
    bool first = true;
    size_t r = 0;
    auto sep = [&] {
      if (!first) os << ",";
      first = false;
    };
    unsigned end = all.first; // of what was written before
    for (const auto &k : kids) {
      bool between = r < runs.size() && runs[r].first < k.first.first;
      for (; r < runs.size() && runs[r].first < k.first.first; r++) sep(), lostStmt(os, file, runs[r]), end = runs[r].second;
      // the parser's error between two statements: the first is no whole one. A block after it is run under what is
      // not known (FOREACH(x, l) { … }: how often, if at all); before any other, how the two hang together is not known
      unsigned broke = placed && !between && end > all.first ? misparsed(file, end - 1, k.first.first) : k.first.first + 1;
      sep();
      if (broke <= k.first.first && isa_and_nonnull<CompoundStmt>(k.second)) {
        os << "{\"c\":\"Under\",\"s\":" << end << ",\"e\":" << k.first.second;
        part(os, "body", k.second);
        os << "}";
      } else {
        if (broke <= k.first.first) lostStmt(os, file, {broke, k.first.first}), os << ",";
        node(os, k.second);
      }
      end = k.first.second;
    }
    for (; r < runs.size(); r++) sep(), lostStmt(os, file, runs[r]);
    locals = outer;
  }

  // guessed reports a type written through a typedef clang found invalid, at any depth of the type's structure.
  bool guessed(QualType q, unsigned depth = 0) {
    if (!facts || (!facts->erred && made.empty()) || q.isNull() || depth > 64) return false;
    const Type *t = q.getTypePtr();
    auto it = guesses.find(t);
    if (it != guesses.end()) return it->second;
    bool g = false;
    if (const auto *tt = dyn_cast<TypedefType>(t)) g = tt->getDecl()->isInvalidDecl() || made.count(tt->getDecl()) || guessed(tt->desugar(), depth + 1);
    else if (const auto *pt = dyn_cast<PointerType>(t)) g = guessed(pt->getPointeeType(), depth + 1);
    else if (const auto *rt = dyn_cast<ReferenceType>(t)) g = guessed(rt->getPointeeTypeAsWritten(), depth + 1);
    else if (const auto *at = dyn_cast<ArrayType>(t)) g = guessed(at->getElementType(), depth + 1);
    else if (const auto *ft = dyn_cast<FunctionType>(t)) {
      g = guessed(ft->getReturnType(), depth + 1);
      if (const auto *fp = dyn_cast<FunctionProtoType>(ft))
        for (QualType p : fp->param_types()) g = g || guessed(p, depth + 1);
    } else {
      QualType d = q.getSingleStepDesugaredType(ctx);
      if (d.getTypePtr() != t) g = guessed(d, depth + 1);
    }
    guesses[t] = g;
    return g;
  }

  // enumKnown reports whether clang's value of enumerator c is the source's: the initialiser the source
  // writes is one clang read (an initialiser naming an undeclared identifier is dropped: the enumerator has none,
  // and clang counts on from 0), and an enumerator with no initialiser follows one whose value is known.
  bool enumKnown(const EnumConstantDecl *c) {
    const auto *ed = dyn_cast<EnumDecl>(c->getDeclContext());
    if (!ed) return !c->isInvalidDecl();
    bool known = true;
    for (const EnumConstantDecl *e : ed->enumerators()) {
      if (const Expr *init = e->getInitExpr()) known = !init->containsErrors() && !e->isInvalidDecl() && !standIn(init);
      else if (writesInit(e)) known = false; // the source gives a value clang dropped
      else known = known && !e->isInvalidDecl();
      if (e == c) return known;
    }
    return known;
  }

  // writesInit reports an enumerator whose name the source follows with = (an initialiser is written).
  bool writesInit(const EnumConstantDecl *e) {
    llvm::Optional<Token> t = Lexer::findNextToken(e->getLocation(), sm, ctx.getLangOpts());
    return t.hasValue() && t->is(tok::equal);
  }

  // corrected reports a declaration whose type clang wrote through a typedef it chose by typo correction:
  // an unknown type name with a near one in scope (uint8x16_t on a target without it, read as uint16_t) is built on
  // the near one, with no invalid mark. The name the source spells at the type's place is not the typedef's.
  bool corrected(const DeclaratorDecl *d) {
    if (!facts || !facts->erred) return false;
    const TypeSourceInfo *ts = d->getTypeSourceInfo();
    if (!ts) return false;
    for (TypeLoc tl = ts->getTypeLoc(); !tl.isNull(); tl = tl.getNextTypeLoc()) {
      auto tdl = tl.getAs<TypedefTypeLoc>();
      if (tdl.isNull() || tdl.getNameLoc().isInvalid()) continue;
      llvm::SmallString<64> buf;
      bool bad = false;
      StringRef spelled = Lexer::getSpelling(sm.getSpellingLoc(tdl.getNameLoc()), buf, sm, ctx.getLangOpts(), &bad);
      if (!bad && spelled != tdl.getTypedefNameDecl()->getName()) return true;
    }
    return false;
  }

  // invalidRecord reports a record type (or an array of one) whose declaration clang found invalid: a member's type
  // is not the source's, so neither are the record's size and its members' offsets.
  bool invalidRecord(QualType q) {
    if (q.isNull() || q->isDependentType()) return false;
    if (unsized(q)) return true;
    const RecordDecl *rd = ctx.getBaseElementType(q)->getAsRecordDecl();
    return rd && rd->isInvalidDecl();
  }

  // mentions reports a name of unknown among the tokens from b to the end of the token at e.
  bool mentions(SourceLocation b, SourceLocation e) {
    if (unknown.empty() || !facts || b.isInvalid() || e.isInvalid()) return false;
    std::pair<FileID, unsigned> from = sm.getDecomposedExpansionLoc(b);
    if (sm.getDecomposedExpansionLoc(e).first != from.first) return true; // a range over two files: not decided
    unsigned to = endOff(e);
    auto it = facts->named.find(from.first);
    if (it == facts->named.end()) return false;
    const auto &v = it->second;
    auto at = std::lower_bound(v.begin(), v.end(), from.second, [](const auto &x, unsigned o) { return x.first < o; });
    for (; at != v.end() && at->first < to; ++at)
      if (unknown.count(at->second)) return true;
    return false;
  }

  // badRef is set when a reference to an invalid declaration is written: clang gave that declaration a type of
  // its own to go on (an unknown type name becomes int), so code reading it has no meaning the source states.
  bool badRef = false;

  // closeRefs ends a declaration whose parts were written since badRef was outer: it writes "badref" when one of
  // them named an invalid declaration, and leaves badRef set for the declaration enclosing this one.
  void closeRefs(llvm::raw_ostream &os, bool outer) {
    if (badRef) os << ",\"badref\":true";
    badRef = badRef || outer;
  }

  unsigned endOff(SourceLocation loc) {
    SourceLocation e = sm.getExpansionLoc(loc);
    SourceLocation after = Lexer::getLocForEndOfToken(e, 0, sm, ctx.getLangOpts());
    return sm.getDecomposedLoc(after.isValid() ? after : e).second;
  }

  // range writes a node's range. A declaration clang could not finish (a parameter of an unknown type) may end
  // nowhere: its range is then its first token.
  void range(llvm::raw_ostream &os, SourceRange r) {
    unsigned s = off(r.getBegin());
    unsigned e = r.getEnd().isValid() ? endOff(r.getEnd()) : 0;
    if (e < s) e = endOff(r.getBegin());
    os << "\"s\":" << s << ",\"e\":" << e;
  }

  // conversion is the type a conversion function converts to, spelled whole (its first declaration's spelling when
  // it depends on a template's parameters, else its canonical one, the same for every declaration of the function).
  // clang prints a class type inside such a function's name by its declaration's name alone (operator Action for
  // operator Action<void ()>) and builds the USR from that print, so the conversions of one class to two
  // specializations of one template would share a name, and outside a function a USR: both are given the type.
  std::string conversion(const CXXConversionDecl *cv) {
    QualType t = cast<CXXConversionDecl>(cv->getFirstDecl())->getConversionType();
    return plain((t->isDependentType() ? t : t.getCanonicalType()).getAsString(qp));
  }

  std::string usr(const Decl *d) {
    llvm::SmallString<128> buf;
    if (index::generateUSRForDecl(d, buf)) return "";
    std::string out = buf.str().str();
    if (const auto *cv = dyn_cast<CXXConversionDecl>(d)) out += "#" + conversion(cv);
    const auto *fd = dyn_cast<FunctionDecl>(d);
    if (!fd) return out;
    const FunctionDecl *first = fd->getCanonicalDecl();
    // clang names a function with internal linkage by the base name of its first declaration's file (c:fs.c@F@work),
    // and drops the named namespaces around an anonymous one (c:simd.h@aN@S@simd8@F@simd8# for a member of
    // arm64::{anonymous}::simd8 and of icelake's), so the static functions of one name in unix/fs.c and win/fs.c,
    // and the members of two such classes declared in arm64/simd.h and icelake/simd.h, had one identity. Such a
    // function is its translation unit's own and is given a checkout path: a member its class's file (its first
    // declaration's); any other function the file that defines it in this unit (a header's own definition is the
    // header's, whichever unit includes it; a function a header only declares static is each defining file's),
    // or its first declaration's where the unit has none.
    if (!fd->isExternallyVisible()) {
      const FunctionDecl *def = isa<CXXMethodDecl>(fd) ? nullptr : fd->getDefinition();
      out += "@" + file((def ? def : first)->getLocation());
    }
    // overloads of one name and one parameter list, told apart by an enable_if attribute or a requires-clause alone
    // (Lock(Mode) beside Lock(Mode) __attribute__((enable_if(…)))), are one USR to clang: each is given the offset
    // of its first declaration, so each is its own callable and a call names the one clang selected
    // A function template's USR leaves out its result type, so two templates told apart only by a dependent result
    // (SFINAE in a trailing decltype: googletest's two MatcherBase::MatchAndExplainImpl) are one USR too: each is
    // given its first declaration's offset the same way.
    bool sfinaeResult = first->getDescribedFunctionTemplate() && first->getReturnType()->isInstantiationDependentType();
    if (first->hasAttr<EnableIfAttr>() || first->getTrailingRequiresClause() || sfinaeResult) out += "@" + std::to_string(off(first->getLocation()));
    return out;
  }

  // type writes a type: its spelling and its canonical form as a term (typeTerm).
  void type(llvm::raw_ostream &os, const char *key, QualType q, bool notKnown = false) {
    if (q.isNull()) return;
    os << ",\"" << key << "\":";
    typeTerm(os, q, true, notKnown);
  }

  // typeTerm writes a type's canonical form: its clang class, and by class what it is made of: the pointee of a
  // pointer or reference, the element and length of an array, the result and parameters of a function, the
  // qualified name of a record or enum (an enum with its underlying integer), the name of a builtin. A record is
  // never expanded, so the term is finite.
  void typeTerm(llvm::raw_ostream &os, QualType q, bool top, bool notKnown = false) {
    QualType c = q.getCanonicalType();
    os << "{\"class\":";
    str(os, c->getTypeClassName());
    if (top) {
      os << ",\"spell\":";
      str(os, typeName(q));
      if (notKnown || (!whole() && guessed(q))) { // made on a stand-in for a type nothing declares
        notRead++;
        os << ",\"guess\":true";
      }
    }
    if (c->isPointerType() || c->isReferenceType()) {
      os << ",\"elem\":";
      typeTerm(os, c->getPointeeType(), false);
    } else if (const ArrayType *at = ctx.getAsArrayType(c)) {
      os << ",\"elem\":";
      typeTerm(os, at->getElementType(), false);
      if (const auto *ca = dyn_cast<ConstantArrayType>(at); ca && (made.empty() || ca->getSize().getLimitedValue() < StandIns::madeValue / 64)) os << ",\"len\":" << ca->getSize().getZExtValue();
    } else if (const auto *fp = c->getAs<FunctionProtoType>()) {
      os << ",\"result\":";
      typeTerm(os, fp->getReturnType(), false);
      os << ",\"params\":[";
      for (unsigned i = 0; i < fp->getNumParams(); i++) {
        if (i) os << ",";
        typeTerm(os, fp->getParamType(i), false);
      }
      os << "]";
      if (fp->isVariadic()) os << ",\"variadic\":true";
    } else if (const auto *fn = c->getAs<FunctionNoProtoType>()) {
      os << ",\"result\":";
      typeTerm(os, fn->getReturnType(), false);
    } else if (const auto *et = c->getAs<EnumType>()) {
      os << ",\"enum\":";
      str(os, qname(et->getDecl()));
      // an enum named before any definition (enum mode m, with mode's header absent) has no underlying integer
      QualType it = et->getDecl()->getIntegerType();
      if (const auto *ib = it.isNull() ? nullptr : it->getAs<BuiltinType>()) {
        os << ",\"builtin\":";
        str(os, ib->getName(ctx.getPrintingPolicy()));
      }
    } else if (const auto *rt = c->getAs<RecordType>(); rt && isa<CXXRecordDecl>(rt->getDecl()) &&
               cast<CXXRecordDecl>(rt->getDecl())->isLambda()) {
      os << ",\"lambda\":true";
      // a closure type clang could not complete (an error in the lambda) has no call operator
      if (const CXXMethodDecl *op = cast<CXXRecordDecl>(rt->getDecl())->getLambdaCallOperator()) {
        os << ",\"result\":";
        typeTerm(os, op->getReturnType(), false);
        os << ",\"params\":[";
        for (unsigned i = 0; i < op->getNumParams(); i++) {
          if (i) os << ",";
          typeTerm(os, op->getParamDecl(i)->getType(), false);
        }
        os << "]";
      }
    } else if (const auto *rt = c->getAs<RecordType>()) {
      os << ",\"record\":";
      str(os, recordName(rt->getDecl()));
      if (file(rt->getDecl()->getLocation()).empty()) os << ",\"system\":true";
      if (const auto *rd = dyn_cast<CXXRecordDecl>(rt->getDecl()))
        if (rd->hasDefinition() && !rd->hasTrivialDestructor()) os << ",\"dtor\":true";
    } else if (const auto *bt = c->getAs<BuiltinType>()) {
      os << ",\"builtin\":";
      str(os, bt->getName(ctx.getPrintingPolicy()));
    }
    if (c.isConstQualified()) os << ",\"const\":true";
    os << "}";
  }

  // part writes a named child (null when absent).
  void part(llvm::raw_ostream &os, const char *key, const Stmt *s) {
    os << ",\"" << key << "\":";
    node(os, s);
  }

  // standardStream is the name the C standard gives the stream a DeclRefExpr reads, where the program writes one of
  // its three names (C11 7.21.1: stdin, stdout and stderr are macros that expand to expressions of type FILE *) and the
  // declaration the macro leads to is a variable of a header outside the repository: a library may keep the stream in a
  // variable of its own (Apple's stdio.h: extern FILE *__stderrp; #define stderr __stderrp; glibc's: extern FILE
  // *stderr; #define stderr stderr). The stream is the program's to name, and the same read is the same variable on
  // every system; the library's variable behind it is not what the program says. "" when the name written is no
  // standard stream's, or the variable is the repository's own.
  std::string standardStream(const DeclRefExpr *e) {
    const auto *vd = dyn_cast<VarDecl>(e->getDecl());
    if (!vd || !file(vd->getLocation()).empty() || !e->getLocation().isMacroID()) return {};
    // the token the macro's own expansion stands for: stderr itself, or stderr written in a macro of the program's
    SourceLocation written = sm.getImmediateExpansionRange(e->getLocation()).getBegin();
    llvm::SmallString<32> spelled;
    llvm::StringRef name = Lexer::getSpelling(written, spelled, sm, ctx.getLangOpts());
    return StandIns::standardStream(name) ? name.str() : std::string();
  }

  // ref writes the declaration a node names: its kind, names, identity, owner and the properties dispatch and
  // linkage read. A local variable or parameter is identified by its declaration's offset in the function. as, where
  // not empty, is the name the node gives the declaration in the place of its own (standardStream).
  void ref(llvm::raw_ostream &os, const char *key, const Decl *d, const std::string &as = {}) {
    if (!d) return;
    if (d->isInvalidDecl() && whole()) badRef = true;
    // a template instantiation is named by the template's own declaration (its pattern): the one the index declares,
    // with its USR, signature and overload ordinal. The operator== clang declares beside a defaulted operator<=> is
    // made from it as if instantiated, and names it as its pattern: it is an operator of its own, not one of it
    // (named by its pattern, the class's two operators were one declaration listed twice, and its file failed). The
    // operators are compared, not the names: a constructor's name is its class's type, its pattern's another.
    if (const auto *fd = dyn_cast<FunctionDecl>(d))
      if (const FunctionDecl *pat = fd->getTemplateInstantiationPattern(); pat && pat->getOverloadedOperator() == fd->getOverloadedOperator()) d = pat;
    os << ",\"" << key << "\":{\"kind\":";
    str(os, d->getDeclKindName());
    if (const auto *nd = dyn_cast<NamedDecl>(d)) {
      os << ",\"name\":";
      const auto *asField = dyn_cast<FieldDecl>(nd);
      const auto *asConv = dyn_cast<CXXConversionDecl>(nd);
      str(os, !as.empty() ? as : asField ? fieldName(asField) : asConv ? "operator " + conversion(asConv) : memberName(nd));
      os << ",\"q\":";
      str(os, !as.empty() ? as : qualified(nd));
    }
    os << ",\"usr\":";
    str(os, usr(d));
    if (const auto *vd = dyn_cast<VarDecl>(d)) {
      if (foreign(vd)) os << ",\"foreign\":true"; // no local of the function being written: named for its value
      else if (vd->isLocalVarDeclOrParm() && !vd->isStaticLocal()) os << ",\"local\":" << localId(vd->getLocation());
      if (vd->getType()->isReferenceType()) os << ",\"reftype\":true";
      if (!vd->isLocalVarDeclOrParm() || vd->isStaticLocal())
        if (!vd->isExternallyVisible()) os << ",\"internal\":true";
    }
    if (const auto *fd = dyn_cast<FunctionDecl>(d)) {
      if (!fd->isExternallyVisible()) os << ",\"internal\":true";
      if (fd->isExternC()) os << ",\"externc\":true";
      std::string sig = "(";
      for (unsigned i = 0; i < fd->getNumParams(); i++) {
        if (i) sig += ", ";
        sig += paramType(fd->getParamDecl(i));
      }
      sig += ")";
      if (const auto *md = dyn_cast<CXXMethodDecl>(fd))
        if (md->isConst()) sig += " const";
      os << ",\"sig\":";
      str(os, sig);
    }
    if (const auto *md = dyn_cast<CXXMethodDecl>(d)) {
      os << ",\"owner\":";
      str(os, recordName(md->getParent()));
      if (md->isVirtual()) os << ",\"virtual\":true";
      if (md->getParent()->isLambda()) os << ",\"lambda\":true";
    }
    if (const auto *fd = dyn_cast<FieldDecl>(d)) {
      os << ",\"owner\":";
      str(os, recordName(fd->getParent()));
      if (fd->getType()->isReferenceType()) os << ",\"reftype\":true";
      if (fd->getParent()->isUnion() && !fd->getParent()->field_empty()) { // a union's members are one storage
        os << ",\"storage\":";
        str(os, fieldName(*fd->getParent()->field_begin()));
      }
    }
    if (d->isImplicit()) os << ",\"implicit\":true";
    std::string f = file(d->getLocation());
    if (const auto *fd = dyn_cast<FunctionDecl>(d))
      if (fd->getBuiltinID() != 0) { // a compiler builtin: clang declares it where first used, it is no repository code
        f = "";
        os << ",\"builtin\":true";
      }
    os << ",\"file\":";
    str(os, f);
    os << "}";
  }

  // qualified is a declaration's qualified name; a static local's is its function's, then ::, its own and @ its
  // offset (storage of the program, named apart from every other static local of its name, in any block).
  // recordName names a class: an explicit or partial specialization by its own name with its arguments (Box<int>),
  // which is its own declaration; an instantiation by the template or partial specialization it is made from, the
  // declaration the index holds.
  std::string recordName(const NamedDecl *d) {
    if (const auto *td = dyn_cast<TagDecl>(d); td && td->getName().empty()) {
      if (const TypedefNameDecl *tn = anonTypedef(td)) return qname(tn); // typedef struct {…} P
      // an anonymous struct, union or enum: named by its position, which tells one from another in a file
      return qname(d) + "@" + position(td);
    }
    if (const auto *sd = dyn_cast<ClassTemplateSpecializationDecl>(d)) {
      if (sd->getSpecializationKind() == TSK_ExplicitSpecialization || isa<ClassTemplatePartialSpecializationDecl>(sd)) {
        std::string out;
        llvm::raw_string_ostream o(out);
        sd->getNameForDiagnostic(o, qp, true);
        return plain(o.str());
      }
      auto from = sd->getSpecializedTemplateOrPartial();
      if (auto *ps = from.dyn_cast<ClassTemplatePartialSpecializationDecl *>()) return recordName(ps);
    }
    // a class declared in a function has no qualified name of its own (two functions of a file may each declare a
    // State): it is named by its position too
    if (isa<TagDecl>(d) && d->getParentFunctionOrMethod())
      return qname(d) + "@" + std::to_string(off(d->getLocation()));
    return qname(d);
  }

  // anonTypedef is the typedef that names anonymous tag td (typedef struct {…} P), or null. clang records it on the
  // tag, except where it found the tag invalid (a member of a type the unit does not declare): it gives such a tag
  // no name, and the typedef declared with it is then the next declaration of its context, naming the tag itself.
  // Named by its position there and by P in a unit that declares the member's type, one struct of a header was two
  // declarations of P (the struct and a typedef of P) in one file.
  const TypedefNameDecl *anonTypedef(const TagDecl *td) {
    if (const TypedefNameDecl *tn = td->getTypedefNameForAnonDecl()) return tn;
    if (!td->isInvalidDecl()) return nullptr;
    const auto *tn = dyn_cast_or_null<TypedefNameDecl>(td->getNextDeclInContext());
    if (!tn) return nullptr;
    const auto *et = dyn_cast<ElaboratedType>(tn->getUnderlyingType().getTypePtr());
    if (!et || et->getOwnedTagDecl() != td || tn->getUnderlyingType().hasQualifiers()) return nullptr;
    return tn;
  }

  // position tells an anonymous record or enum (and the member it makes) from every other one of its file: its offset. All that one macro
  // expands to has the offset of its use: the second one there and the ones after it are numbered, in their order.
  std::string position(const Decl *d) {
    std::string at = std::to_string(off(d->getLocation()));
    if (!d->getLocation().isMacroID()) return at;
    if (!numbered) {
      numbered = true;
      struct Find : RecursiveASTVisitor<Find> {
        bool VisitTagDecl(TagDecl *t) {
          if (t->getName().empty() && t->getLocation().isMacroID()) found.push_back(t);
          return true;
        }
        std::vector<const Decl *> found;
      } find;
      find.TraverseDecl(ctx.getTranslationUnitDecl());
      std::map<std::pair<FileID, unsigned>, std::set<SourceLocation>> there; // the places in one expansion, in its order
      auto key = [&](const Decl *x) { return sm.getDecomposedExpansionLoc(x->getLocation()); };
      for (const Decl *x : find.found) there[key(x)].insert(x->getLocation());
      for (const Decl *x : find.found) {
        const std::set<SourceLocation> &all = there[key(x)];
        numbers[x] = std::distance(all.begin(), all.find(x->getLocation()));
      }
    }
    auto it = numbers.find(d);
    return it == numbers.end() || it->second == 0 ? at : at + "." + std::to_string(it->second);
  }
  bool numbered = false;
  llvm::DenseMap<const Decl *, unsigned> numbers;

  // fieldName is a member's name; an anonymous struct or union member (struct { int a; }; inside a record), which
  // has none, is named by its position, as an anonymous record is: a record may hold several.
  std::string fieldName(const FieldDecl *fd) {
    if (fd->isAnonymousStructOrUnion()) return "(anonymous)@" + position(fd->getType()->getAsRecordDecl());
    return fd->getNameAsString();
  }

  // memberName is a declaration's own name; a constructor's or destructor's is its class's name ([class.ctor],
  // [class.dtor]), never the injected class name a class template's members print with its parameters
  // (basic_string<_CharT, _Traits, _Alloc>), which differs between libraries and from the class's.
  std::string memberName(const NamedDecl *nd) {
    if (const auto *cd = dyn_cast<CXXConstructorDecl>(nd)) return cd->getParent()->getNameAsString();
    if (const auto *dd = dyn_cast<CXXDestructorDecl>(nd)) return "~" + dd->getParent()->getNameAsString();
    return nd->getNameAsString();
  }

  std::string qualified(const NamedDecl *nd) {
    if (isa<RecordDecl>(nd) || isa<EnumDecl>(nd)) return recordName(nd);
    if (const auto *cv = dyn_cast<CXXConversionDecl>(nd)) return recordName(cv->getParent()) + "::operator " + conversion(cv);
    if (isa<CXXConstructorDecl>(nd) || isa<CXXDestructorDecl>(nd))
      return qname(cast<CXXMethodDecl>(nd)->getParent()) + "::" + memberName(nd);
    if (const auto *vd = dyn_cast<VarDecl>(nd))
      if (vd->isStaticLocal())
        if (const auto *fd = dyn_cast_or_null<FunctionDecl>(vd->getParentFunctionOrMethod()))
          return qname(fd) + "::" + vd->getNameAsString() + "@" + std::to_string(localId(vd->getLocation()));
    return qname(nd);
  }

  // variable writes a variable of static storage the program owns (file scope, a static member, a static local):
  // its type and its initialiser.
  void variable(llvm::raw_ostream &os, const VarDecl *vd, const std::string &f) {
    const unsigned before = notRead;
    os << "{\"decl\":\"Var\",\"file\":";
    str(os, f);
    os << ",\"at\":" << off(vd->getLocation()); // the name's offset: what tells one declaration of a file from another
    ref(os, "self", vd);
    os << ",";
    range(os, vd->getSourceRange());
    type(os, "t", vd->getType());
    if (vd->isInvalidDecl() || guessed(vd->getType()) || corrected(vd)) os << ",\"invalid\":true";
    if (vd->isStaticLocal()) os << ",\"staticlocal\":true";
    if (vd->isStaticDataMember()) access(os, vd->getCanonicalDecl()->getAccess());
    bool outer = badRef;
    badRef = false;
    os << ",\"init\":";
    node(os, vd->getInit());
    if (mentions(vd->getBeginLoc(), vd->getEndLoc())) badRef = true;
    giveUp(vd->getInit());
    closeRefs(os, outer);
    if (!whole()) os << ",\"parts\":true";
    unread(os, before);
    os << "}";
  }

  // specials writes the destructor and the default constructor of a record type that are not trivial: what an
  // implicit special member of a class holding it (as a base or a member) calls.
  void specials(llvm::raw_ostream &os, QualType t) {
    const auto *rd = t.isNull() ? nullptr : t->getAsCXXRecordDecl();
    if (!rd || !rd->hasDefinition()) return;
    if (!rd->hasTrivialDestructor()) ref(os, "dtor", rd->getDestructor());
    if (!rd->hasTrivialDefaultConstructor())
      for (const CXXConstructorDecl *cd : rd->ctors())
        if (cd->isDefaultConstructor()) {
          ref(os, "dctor", cd);
          break;
        }
  }

  void node(llvm::raw_ostream &os, const Stmt *s) {
    if (!s) {
      os << "null";
      return;
    }
    // a braced list that is its one value (U p{U(v)}, a reference member bound by r{u}: [dcl.init.list] gives the
    // object that value, or binds the reference to it) is no initialisation of members: the value is written
    if (const auto *il = dyn_cast<InitListExpr>(s))
      if (il->isSemanticForm() && il->isTransparent()) {
        node(os, il->getInit(0));
        return;
      }
    os << "{\"c\":";
    str(os, s->getStmtClassName());
    os << ",";
    range(os, s->getSourceRange());
    const auto *ex = dyn_cast<Expr>(s);
    expansion(os, ex ? ex->getExprLoc() : s->getBeginLoc());
    if (const auto *e = ex) {
      const auto *me = whole() ? nullptr : dyn_cast<MemberExpr>(s);
      type(os, "t", e->getType(), me && me->getMemberDecl()->isInvalidDecl()); // a member whose type is not the source's
      if (e->isGLValue()) os << ",\"lv\":true";
      if (guessed(e->getType()) && whole()) badRef = true;
    }
    if (const auto *e = dyn_cast<DeclRefExpr>(s); e && !whole() && (made.count(e->getDecl()) || (isa<VarDecl>(e->getDecl()) && e->getDecl()->isInvalidDecl()))) {
      if (made.count(e->getDecl()) && StandIns::standardStream(e->getDecl()->getName())) {
        os << ",\"ref\":{\"kind\":\"Var\",\"name\":";
        str(os, e->getDecl()->getName());
        os << ",\"q\":";
        str(os, e->getDecl()->getName());
        os << ",\"externc\":true}}";
        return;
      }
      notRead++;
      os << ",\"unknown\":true}"; // what the name declares is not known
      return;
    }
    if (const auto *e = dyn_cast<RecoveryExpr>(s); e && !whole()) {
      FileID file = sm.getDecomposedExpansionLoc(e->getBeginLoc()).first;
      Span all, at;
      std::vector<Span> has;
      bool placed = span(e->getSourceRange(), file, all);
      for (const Stmt *c : static_cast<const Stmt *>(e)->children())
        if (c && span(c->getSourceRange(), file, at)) has.push_back(at);
      if (placed) {
        std::vector<Span> runs = lostRuns(file, all.first, all.second, has);
        if (!runs.empty()) lost(os, file, runs);
      }
    }
    if (isa<IfStmt>(s) || isa<WhileStmt>(s) || isa<ForStmt>(s) || isa<DoStmt>(s) || isa<SwitchStmt>(s) || isa<CaseStmt>(s) || isa<DefaultStmt>(s))
      lostBeside(os, s, {});
    if (const auto *x = dyn_cast<LabelStmt>(s)) lostBeside(os, s, {SourceRange(x->getIdentLoc(), x->getIdentLoc())});
    if (const auto *e = dyn_cast<DeclRefExpr>(s)) {
      ref(os, "ref", e->getDecl(), standardStream(e));
      Expr::EvalResult fv; // a foreign constant: the integer it is, when it is one
      if (foreign(e->getDecl()) && !e->isValueDependent() && e->getType()->isIntegralOrEnumerationType() && e->EvaluateAsInt(fv, ctx)) {
        os << ",\"v\":";
        str(os, llvm::toString(fv.Val.getInt(), 10));
      }
      if (const auto *ec = dyn_cast<EnumConstantDecl>(e->getDecl()); ec && enumKnown(ec)) {
        os << ",\"v\":"; // an enumerator whose value clang could not read has none (enumKnown)
        str(os, llvm::toString(ec->getInitVal(), 10));
      }
    }
    if (isa<UnaryExprOrTypeTraitExpr>(s) || isa<OffsetOfExpr>(s)) {
      const auto *e = cast<Expr>(s);
      Expr::EvalResult r;
      const auto *ue = dyn_cast<UnaryExprOrTypeTraitExpr>(s);
      const auto *oe = dyn_cast<OffsetOfExpr>(s);
      if (invalidRecord(ue ? ue->getTypeOfArgument() : oe->getTypeSourceInfo()->getType())) {
        os << ",\"invalid\":true"; // clang's number is computed on its stand-ins for the members it could not read
      } else if (!e->isValueDependent() && e->EvaluateAsInt(r, ctx)) {
        os << ",\"v\":";
        str(os, llvm::toString(r.Val.getInt(), 10));
      }
    }
    if (const auto *e = dyn_cast<MemberExpr>(s)) {
      ref(os, "ref", e->getMemberDecl());
      if (e->isArrow()) os << ",\"arrow\":true";
      if (e->hasQualifier()) os << ",\"qualified\":true";
    }
    // a dependent name (t.v, T::v in a template): only an instantiation resolves it, so the name is all it states
    // (none when it is no identifier: an operator, a conversion)
    if (const auto *e = dyn_cast<CXXDependentScopeMemberExpr>(s); e && e->getMember().isIdentifier()) {
      os << ",\"v\":";
      str(os, e->getMember().getAsString());
    }
    if (const auto *e = dyn_cast<DependentScopeDeclRefExpr>(s); e && e->getDeclName().isIdentifier()) {
      os << ",\"v\":";
      str(os, e->getDeclName().getAsString());
    }
    // a designated initialiser of a dependent type (T{.v = 1}): the field names it designates and no field resolves,
    // joined by '.'
    if (const auto *e = dyn_cast<DesignatedInitExpr>(s)) {
      std::string names;
      for (const auto &d : e->designators())
        if (d.isFieldDesignator() && !d.getField() && d.getFieldName()) names += (names.empty() ? "" : ".") + d.getFieldName()->getName().str();
      if (!names.empty()) {
        os << ",\"v\":";
        str(os, names);
      }
    }
    // an aggregate's list initialises its base-class subobjects first, one value each, then its members
    // ([dcl.init.aggr]): how many of the list's values are bases', as the record the list is of has them (an
    // instantiation's own, which a pack of bases makes differ from its template's)
    if (const auto *e = dyn_cast<InitListExpr>(s))
      if (const auto *rd = e->getType()->getAsCXXRecordDecl())
        if (rd->hasDefinition() && rd->getNumBases() > 0) os << ",\"bases\":" << rd->getNumBases();
    if (const auto *e = dyn_cast<CallExpr>(s)) ref(os, "callee", e->getCalleeDecl());
    if (const auto *e = dyn_cast<CXXConstructExpr>(s)) ref(os, "callee", e->getConstructor());
    if (const auto *e = dyn_cast<CXXDeleteExpr>(s)) {
      QualType t = e->getDestroyedType();
      if (const auto *rd = t.isNull() ? nullptr : t->getAsCXXRecordDecl())
        if (rd->hasDefinition()) ref(os, "dtor", rd->getDestructor());
    }
    if (const auto *e = dyn_cast<CXXNewExpr>(s); e && e->isArray()) { // its children: the length (null: none written), the initialiser, what the allocator is given
      os << ",\"array\":true";
      if (e->hasInitializer()) os << ",\"filled\":true";
      if (const auto size = e->getArraySize(); size && *size && !(*size)->isInstantiationDependent() && (*size)->isCXX11ConstantExpr(ctx)) os << ",\"fixed\":true"; // known as it is compiled, where a wrong one is refused
      if (e->shouldNullCheckAllocation()) os << ",\"nullable\":true"; // the allocator throws nothing: a length too large gives a null pointer
    }
    if (const auto *e = dyn_cast<BinaryOperator>(s)) {
      os << ",\"op\":";
      str(os, e->getOpcodeStr());
    }
    if (const auto *e = dyn_cast<UnaryOperator>(s)) {
      os << ",\"op\":";
      str(os, UnaryOperator::getOpcodeStr(e->getOpcode()));
      if (e->isPostfix()) os << ",\"post\":true";
    }
    if (const auto *e = dyn_cast<CastExpr>(s)) {
      os << ",\"cast\":";
      str(os, e->getCastKindName());
    }
    if (const auto *e = dyn_cast<IntegerLiteral>(s)) {
      os << ",\"v\":";
      str(os, llvm::toString(e->getValue(), 10, e->getType()->isSignedIntegerType()));
    }
    if (const auto *e = dyn_cast<CharacterLiteral>(s)) os << ",\"v\":\"" << e->getValue() << "\"";
    if (const auto *e = dyn_cast<CXXBoolLiteralExpr>(s)) os << ",\"v\":\"" << (e->getValue() ? "true" : "false") << "\"";
    if (const auto *e = dyn_cast<FloatingLiteral>(s)) {
      llvm::SmallString<32> buf;
      e->getValue().toString(buf);
      os << ",\"v\":";
      str(os, buf);
    }
    if (const auto *e = dyn_cast<StringLiteral>(s)) {
      os << ",\"v\":";
      str(os, e->getBytes());
    }
    if (const auto *ds = dyn_cast<DeclStmt>(s)) {
      os << ",\"vars\":[";
      bool first = true;
      for (const Decl *d : ds->decls()) {
        if (!first) os << ",";
        first = false;
        os << "{";
        if (const auto *vd = dyn_cast<VarDecl>(d)) {
          if ((vd->isInvalidDecl() || guessed(vd->getType())) && whole()) badRef = true;
          os << "\"kind\":\"Var\",\"name\":";
          str(os, vd->getNameAsString());
          os << ",\"local\":" << localId(vd->getLocation()) << ",";
          range(os, vd->getSourceRange());
          if (vd->isStaticLocal()) {
            os << ",\"static\":true";
            ref(os, "ref", vd);
          }
          type(os, "t", vd->getType());
          if (const auto *rd = vd->getType()->getAsCXXRecordDecl())
            if (rd->hasDefinition() && !rd->hasTrivialDestructor()) ref(os, "dtor", rd->getDestructor());
          if (vd->getType()->isVariableArrayType()) { // a length computed as the declaration runs, one a dimension (null: a constant, which the type has)
            os << ",\"lengths\":[";
            bool outer = true;
            for (const auto *at = ctx.getAsArrayType(vd->getType()); at; at = ctx.getAsArrayType(at->getElementType())) {
              if (!outer) os << ",";
              outer = false;
              const auto *va = dyn_cast<VariableArrayType>(at);
              node(os, va ? va->getSizeExpr() : nullptr);
            }
            os << "]";
          }
          os << ",\"init\":";
          node(os, vd->getInit());
          visible(vd);
        } else {
          os << "\"kind\":";
          str(os, d->getDeclKindName());
          os << ",";
          range(os, d->getSourceRange());
        }
        os << "}";
      }
      os << "]";
      if (torn) { // an initialiser clang lost: what follows a variable's name is in none of the variables' ranges
        FileID file = sm.getDecomposedExpansionLoc(ds->getBeginLoc()).first;
        Span all, at;
        std::vector<Span> has;
        bool placed = span(ds->getSourceRange(), file, all);
        for (const Decl *d : ds->decls())
          if (span(d->getSourceRange(), file, at)) has.push_back(at);
        std::vector<Span> runs;
        if (placed && errored(file, all.first, all.second)) runs = lostRuns(file, all.first, all.second, has);
        if (!runs.empty()) lost(os, file, runs);
      }
      os << "}";
      return;
    }
    // statements whose children() leave absent parts out: their parts by name
    if (const auto *x = dyn_cast<IfStmt>(s)) {
      // C++23's `if consteval` (`if !consteval`) has no condition: it branches on whether it runs in a constant
      // evaluation, and the branch a run of the program takes is the other one
      if (x->isConsteval()) {
        os << ",\"consteval\":\"" << (x->isNegatedConsteval() ? "negated" : "plain") << "\"";
      }
      part(os, "init", x->getInit());
      part(os, "condvar", x->getConditionVariableDeclStmt());
      part(os, "cond", x->getCond());
      part(os, "then", x->getThen());
      part(os, "else", x->getElse());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<WhileStmt>(s)) {
      part(os, "condvar", x->getConditionVariableDeclStmt());
      part(os, "cond", x->getCond());
      part(os, "body", x->getBody());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<ForStmt>(s)) {
      const auto outer = locals;
      part(os, "init", x->getInit());
      part(os, "condvar", x->getConditionVariableDeclStmt());
      part(os, "cond", x->getCond());
      part(os, "inc", x->getInc());
      part(os, "body", x->getBody());
      locals = outer;
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<DoStmt>(s)) {
      part(os, "body", x->getBody());
      part(os, "cond", x->getCond());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<ReturnStmt>(s)) {
      part(os, "value", x->getRetValue());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<SwitchStmt>(s)) {
      part(os, "init", x->getInit());
      part(os, "condvar", x->getConditionVariableDeclStmt());
      part(os, "cond", x->getCond());
      part(os, "body", x->getBody());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<CaseStmt>(s)) {
      part(os, "value", x->getLHS());
      part(os, "rhs", x->getRHS());
      part(os, "body", x->getSubStmt());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<DefaultStmt>(s)) {
      part(os, "body", x->getSubStmt());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<LabelStmt>(s)) {
      labels.insert(x->getDecl());
      os << ",\"label\":";
      str(os, x->getName());
      part(os, "body", x->getSubStmt());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<GotoStmt>(s)) {
      jumps.insert(x->getLabel());
      os << ",\"label\":";
      str(os, x->getLabel()->getName());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<CXXTryStmt>(s)) {
      part(os, "body", x->getTryBlock());
      os << ",\"n\":[";
      for (unsigned i = 0; i < x->getNumHandlers(); i++) {
        if (i) os << ",";
        node(os, x->getHandler(i));
      }
      os << "]}";
      return;
    }
    if (const auto *x = dyn_cast<CXXCatchStmt>(s)) {
      if (const VarDecl *vd = x->getExceptionDecl()) {
        os << ",\"catchvar\":{\"kind\":\"Var\",\"name\":";
        str(os, vd->getNameAsString());
        os << ",\"local\":" << localId(vd->getLocation()) << ",";
        range(os, vd->getSourceRange());
        type(os, "t", vd->getType());
        os << "}";
      }
      part(os, "body", x->getHandlerBlock());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<LambdaExpr>(s)) {
      const CXXMethodDecl *op = x->getCallOperator();
      os << ",\"lambda\":";
      function(os, op, file(op->getLocation()));
      os << ",\"captures\":[";
      bool firstCap = true;
      for (const LambdaCapture &c : x->captures()) {
        if (!firstCap) os << ",";
        firstCap = false;
        os << "{";
        range(os, c.getLocation());
        if (c.capturesThis()) os << ",\"this\":true";
        if (c.getCaptureKind() == LCK_ByRef) os << ",\"byref\":true";
        if (c.capturesVariable()) {
          const auto *v = c.getCapturedVar();
          os << ",\"name\":";
          str(os, v->getNameAsString());
          os << ",\"local\":" << localId(v->getLocation());
          type(os, "t", cast<ValueDecl>(v)->getType());
          if (const auto *vd = dyn_cast<VarDecl>(v); vd && vd->isInitCapture()) part(os, "init", vd->getInit());
        }
        os << "}";
      }
      // what the body names of the enclosing functions' variables without a capture clang lists (Unlisted): the
      // closure holds each as the lambda's capture default says, by reference under [&], else a copy (a constant
      // named without a capture is read by value)
      Unlisted un(op, x, frame());
      un.TraverseStmt(x->getBody());
      for (const DeclRefExpr *r : un.refs) {
        const auto *v = cast<VarDecl>(r->getDecl());
        if (!firstCap) os << ",";
        firstCap = false;
        os << "{";
        range(os, r->getSourceRange());
        if (x->getCaptureDefault() == LCD_ByRef) os << ",\"byref\":true";
        os << ",\"name\":";
        str(os, v->getNameAsString());
        os << ",\"local\":" << localId(v->getLocation());
        type(os, "t", v->getType());
        os << "}";
      }
      os << "]}";
      return;
    }
    if (const auto *x = dyn_cast<CXXForRangeStmt>(s)) {
      part(os, "init", x->getInit()); // the statement before the loop variable (for (init; x : range))
      part(os, "value", x->getRangeInit());
      const VarDecl *vd = x->getLoopVariable();
      os << ",\"loopvar\":{\"kind\":\"Var\",\"name\":";
      str(os, vd->getNameAsString());
      os << ",\"local\":" << localId(vd->getLocation()) << ",";
      range(os, vd->getSourceRange());
      type(os, "t", vd->getType());
      os << "}";
      part(os, "body", x->getBody());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<CXXDefaultArgExpr>(s)) {
      part(os, "value", x->getExpr());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<CXXDefaultInitExpr>(s)) {
      part(os, "value", x->getExpr());
      os << "}";
      return;
    }
    if (const auto *x = dyn_cast<CXXThrowExpr>(s)) {
      part(os, "value", x->getSubExpr());
      os << "}";
      return;
    }
    os << ",\"n\":[";
    if (const auto *x = dyn_cast<CompoundStmt>(s); x && torn) {
      statements(os, x);
      os << "]}";
      return;
    }
    bool first = true;
    for (const Stmt *c : s->children()) {
      if (!first) os << ",";
      first = false;
      node(os, c);
    }
    os << "]}";
  }

  // access writes a class member's access specifier, as written or the class key's default; none for a declaration
  // no access rule governs (clang reads a C struct's field as public).
  void access(llvm::raw_ostream &os, AccessSpecifier a) {
    switch (a) {
    case AS_public: os << ",\"access\":\"public\""; break;
    case AS_protected: os << ",\"access\":\"protected\""; break;
    case AS_private: os << ",\"access\":\"private\""; break;
    case AS_none: break;
    }
  }

  void function(llvm::raw_ostream &os, const FunctionDecl *fd, const std::string &f) {
    const unsigned before = notRead;
    os << "{\"decl\":\"Function\",\"file\":";
    str(os, f);
    os << ",\"at\":" << off(fd->getLocation()); // the name's offset: what tells one declaration of a file from another
    ref(os, "self", fd);
    os << ",";
    range(os, fd->getSourceRange());
    type(os, "result", fd->getReturnType());
    if (fd->isMain()) os << ",\"main\":true";
    if (!whole()) os << ",\"parts\":true"; // what clang could not read of the body is written in its place
    if (fd->isVariadic()) os << ",\"variadic\":true"; // a C-style ... after the named parameters
    // its doc comment (///, //!, /** */ or /*! */ attached to a declaration of it; clang's rule), as written
    if (const RawComment *rc = ctx.getRawCommentForAnyRedecl(fd)) {
      os << ",\"doc\":";
      str(os, rc->getRawText(sm));
    }
    const Stmt *body = fd->doesThisDeclarationHaveABody() ? fd->getBody() : nullptr;
    if (fd->isInvalidDecl() || guessed(fd->getReturnType())) os << ",\"invalid\":true";
    macro(os, fd->getLocation());
    if (const auto *md = dyn_cast<CXXMethodDecl>(fd)) {
      access(os, md->getCanonicalDecl()->getAccess()); // an out-of-line definition has its class declaration's
      if (md->isPure()) os << ",\"pure\":true";
      if (!md->isStatic()) os << ",\"instance\":true";
      if (const auto *cd = dyn_cast<CXXConstructorDecl>(md)) {
        os << ",\"ctor\":true,\"inits\":[";
        bool firstInit = true;
        for (const CXXCtorInitializer *in : cd->inits()) {
          if (!in->isWritten()) continue;
          if (!firstInit) os << ",";
          firstInit = false;
          os << "{";
          range(os, in->getSourceRange());
          if (const FieldDecl *f = in->getMember()) ref(os, "field", f);
          else {
            os << ",\"base\":true";
            if (const Type *bt = in->getBaseClass()) type(os, "t", QualType(bt, 0));
          }
          os << ",\"init\":";
          node(os, in->getInit());
          os << "}";
        }
        os << "]";
      }
      if (isa<CXXDestructorDecl>(md)) os << ",\"dtor\":true";
      if (md->isImplicit()) {
        const char *sp = "";
        if (isa<CXXDestructorDecl>(md)) sp = "dtor";
        else if (const auto *cd = dyn_cast<CXXConstructorDecl>(md))
          sp = cd->isDefaultConstructor() ? "default" : cd->isCopyConstructor() ? "copy" : cd->isMoveConstructor() ? "move" : "";
        else if (md->isCopyAssignmentOperator()) sp = "copyassign";
        else if (md->isMoveAssignmentOperator()) sp = "moveassign";
        os << ",\"special\":";
        str(os, sp);
      }
    }
    os << ",\"params\":[";
    bool first = true;
    for (const ParmVarDecl *p : fd->parameters()) {
      if (!first) os << ",";
      first = false;
      os << "{\"name\":";
      str(os, p->getNameAsString());
      os << ",\"local\":" << localId(p->getLocation()) << ",";
      range(os, p->getSourceRange());
      type(os, "t", p->getType());
      if (p->isInvalidDecl() || guessed(p->getType()) || corrected(p)) os << ",\"invalid\":true";
      if (p->hasDefaultArg() && !p->hasUnparsedDefaultArg() && !p->hasUninstantiatedDefaultArg()) {
        os << ",\"hasdefault\":true"; // the caller may omit it
        const Expr *de = p->getDefaultArg()->IgnoreImpCasts();
        if (isa<IntegerLiteral>(de) || isa<FloatingLiteral>(de) || isa<CXXBoolLiteralExpr>(de) || isa<StringLiteral>(de) ||
            isa<CharacterLiteral>(de) || isa<CXXNullPtrLiteralExpr>(de)) {
          os << ",\"default\":"; // a literal default: its value
          node(os, de);
        }
      }
      os << "}";
    }
    bool outer = badRef;
    badRef = false;
    os << "],\"body\":";
    emitting.push_back(fd);
    if (whole() || !body) node(os, body);
    else parts(os, fd, body);
    emitting.pop_back();
    if (whole() && body && mentions(body->getBeginLoc(), fd->getEndLoc())) badRef = true;
    giveUp(body);
    closeRefs(os, outer);
    unread(os, before);
    os << "}";
  }

  // parts writes the body of C function fd with what clang lost of it (torn). A body whose tree leaves out a label it
  // jumps to, or that does not end where it began, is written as lost whole.
  void parts(llvm::raw_ostream &os, const FunctionDecl *fd, const Stmt *body) {
    FileID file = sm.getDecomposedExpansionLoc(body->getBeginLoc()).first;
    Span all;
    bool placed = span(body->getSourceRange(), file, all);
    torn = facts && facts->erred && (!placed || errored(file, all.first, all.second) || mentions(body->getBeginLoc(), body->getEndLoc()));
    locals.clear(), labels.clear(), jumps.clear();
    if (!torn) {
      node(os, body);
      return;
    }
    for (const ParmVarDecl *p : fd->parameters()) visible(p);
    std::string text;
    llvm::raw_string_ostream to(text);
    if (placed) node(to, body);
    bool jumpsOut = std::any_of(jumps.begin(), jumps.end(), [&](const LabelDecl *l) { return !labels.count(l); });
    if (placed && !jumpsOut) os << to.str();
    else {
      range(os << "{\"c\":\"Lost\",", body->getSourceRange());
      locals.clear();
      for (const ParmVarDecl *p : fd->parameters()) visible(p);
      if (placed) lost(os, file, {all});
      else os << ",\"calls\":true,\"through\":true";
      os << "}";
    }
    torn = false;
    locals.clear();
  }

  void record(llvm::raw_ostream &os, const RecordDecl *rd, const std::string &f) {
    const unsigned before = notRead;
    std::pair<FileID, unsigned> from = sm.getDecomposedExpansionLoc(rd->getBeginLoc());
    if (facts && facts->erred && errored(from.first, from.second, endOff(rd->getEndLoc()))) notRead++; // it may lack a member
    const auto *cx = dyn_cast<CXXRecordDecl>(rd); // nil for a C record: fields only
    os << "{\"decl\":\"Record\",\"file\":";
    str(os, f);
    os << ",\"at\":" << off(rd->getLocation()); // the name's offset: what tells one declaration of a file from another
    ref(os, "self", rd);
    os << ",";
    range(os, rd->getSourceRange());
    if (rd->hasAttr<FinalAttr>()) os << ",\"final\":true";
    if (cx && cx->isPolymorphic()) os << ",\"polymorphic\":true";
    if (cx && cx->friend_begin() != cx->friend_end()) os << ",\"friends\":true"; // code outside it may access its private members
    if (rd->isUnion()) os << ",\"union\":true";
    os << ",\"bases\":[";
    bool first = true;
    if (cx)
    for (const CXXBaseSpecifier &b : cx->bases()) {
      if (!first) os << ",";
      first = false;
      os << "{";
      range(os, b.getSourceRange());
      type(os, "t", b.getType());
      specials(os, b.getType());
      if (b.isVirtual()) os << ",\"virtual\":true";
      os << "}";
    }
    os << "],\"fields\":[";
    first = true;
    for (const FieldDecl *fd : rd->fields()) {
      if (!first) os << ",";
      first = false;
      os << "{\"name\":";
      str(os, fieldName(fd));
      os << ",";
      range(os, fd->getSourceRange());
      type(os, "t", fd->getType());
      access(os, fd->getAccess());
      if (fd->isInvalidDecl() || guessed(fd->getType())) {
        if (whole()) notRead++;
        os << ",\"invalid\":true";
      }
      specials(os, fd->getType());
      if (const Expr *in = fd->getInClassInitializer()) part(os, "init", in);
      os << "}";
    }
    os << "],\"methods\":[";
    first = true;
    // the members in declaration order: a method, and a member function template's pattern (methods() lists no
    // template: a template defined in its class was declared nowhere, and a call of it named a callable the index
    // never declares, or another overload of its name)
    if (cx)
    for (const Decl *d : cx->decls()) {
      const auto *md = dyn_cast<CXXMethodDecl>(d);
      if (const auto *ft = dyn_cast<FunctionTemplateDecl>(d)) md = dyn_cast<CXXMethodDecl>(ft->getTemplatedDecl());
      if (!md) continue;
      if (!first) os << ",";
      first = false;
      function(os, md, file(md->getLocation()));
    }
    os << "]";
    if (!whole()) os << ",\"parts\":true";
    unread(os, before);
    os << "}";
  }

  // enumeration writes an enum definition with its constants and their values.
  void enumeration(llvm::raw_ostream &os, const EnumDecl *ed, const std::string &f) {
    os << "{\"decl\":\"Enum\",\"file\":";
    str(os, f);
    os << ",\"at\":" << off(ed->getLocation());
    ref(os, "self", ed);
    os << ",";
    range(os, ed->getSourceRange());
    os << ",\"constants\":[";
    bool first = true;
    for (const EnumConstantDecl *c : ed->enumerators()) {
      if (!first) os << ",";
      first = false;
      os << "{\"name\":";
      str(os, c->getNameAsString());
      os << ",\"v\":\"" << c->getInitVal().getSExtValue() << "\",";
      if (!enumKnown(c)) os << "\"unknown\":true,"; // its value is clang's stand-in, not the source's
      range(os, c->getSourceRange());
      os << "}";
    }
    os << "]}";
  }

  // alias writes a typedef or alias declaration with the type it names.
  void alias(llvm::raw_ostream &os, const TypedefNameDecl *td, const std::string &f) {
    os << "{\"decl\":\"Typedef\",\"file\":";
    str(os, f);
    os << ",\"at\":" << off(td->getLocation());
    ref(os, "self", td);
    os << ",";
    range(os, td->getSourceRange());
    type(os, "aliased", td->getUnderlyingType());
    if (td->isInvalidDecl() || guessed(td->getUnderlyingType())) os << ",\"invalid\":true";
    os << "}";
  }

  ASTContext &ctx;
  SourceManager &sm;
  Preprocessor &pp;
  std::string root;
  PrintingPolicy qp; // the unit's policy, every inline namespace written: declaration names (qname)
  PrintingPolicy tp; // QualType::getAsString's, every inline namespace written: signatures and spellings (typeName)
  std::vector<std::pair<std::string, size_t>> inl; // per inline namespace, its full name with :: and its own segment's length
};

// Names fills Emitter::unknown: the name of each variable, function and enumerator outside every function that clang
// found invalid, the declarations whose uses clang drops from the tree. (A member or a tag is not one: its uses stay
// in the tree, under a RecoveryExpr where clang could not read them.)
class Names : public RecursiveASTVisitor<Names> {
public:
  explicit Names(Emitter &em) : em(em) {}
  bool shouldVisitTemplateInstantiations() const { return false; }
  bool VisitNamedDecl(NamedDecl *d) {
    if (isa<ParmVarDecl>(d) || d->getDeclContext()->isFunctionOrMethod()) return true; // its uses are in its function
    if (!(isa<VarDecl>(d) || isa<FunctionDecl>(d) || isa<EnumConstantDecl>(d)) || !d->isInvalidDecl()) return true;
    if (const IdentifierInfo *ii = d->getIdentifier()) em.unknown.insert(ii);
    return true;
  }
  Emitter &em;
};

class Visitor : public RecursiveASTVisitor<Visitor> {
public:
  Visitor(Emitter &em, llvm::raw_ostream &os) : em(em), os(os) {}
  bool shouldVisitTemplateInstantiations() const { return false; }

  bool TraverseDecl(Decl *d) {
    if (d && !isa<TranslationUnitDecl>(d) && em.file(d->getLocation()).empty()) return true;
    // an explicit instantiation (template class U<4>;) declares nothing of its own: its members are the template's,
    // which the index declares once. Written as a second class of the template's name it left the unit with two
    // classes U, and a member defined outside the class with none to belong to. (An explicit or partial
    // specialization is its own class, with its own name: recordName.)
    if (const auto *sd = dyn_cast_or_null<ClassTemplateSpecializationDecl>(d))
      if (sd->getSpecializationKind() != TSK_ExplicitSpecialization && !isa<ClassTemplatePartialSpecializationDecl>(sd)) return true;
    return RecursiveASTVisitor::TraverseDecl(d);
  }

  bool VisitFunctionDecl(FunctionDecl *fd) {
    if (isa<CXXMethodDecl>(fd) && !fd->doesThisDeclarationHaveABody()) return true; // listed with its record
    if (isa<CXXMethodDecl>(fd) && fd->getLexicalDeclContext()->isRecord()) return true;  // defined in its class: listed there
    if (!fd->doesThisDeclarationHaveABody() && !fd->isThisDeclarationADefinition() && fd->getPreviousDecl()) return true;
    sep();
    em.function(os, fd, em.file(fd->getLocation()));
    return true;
  }

  bool VisitVarDecl(VarDecl *vd) {
    if (isa<ParmVarDecl>(vd) || !(vd->isFileVarDecl() || vd->isStaticDataMember() || vd->isStaticLocal())) return true;
    if (vd->isThisDeclarationADefinition() == VarDecl::DeclarationOnly || vd->getDescribedVarTemplate()) return true;
    if (vd->getDeclContext()->isDependentContext()) return true; // a member of a template: per instantiation
    sep();
    em.variable(os, vd, em.file(vd->getLocation()));
    return true;
  }

  bool VisitEnumDecl(EnumDecl *ed) {
    if (!ed->isThisDeclarationADefinition() || ed->getDeclContext()->isFunctionOrMethod()) return true;
    sep();
    em.enumeration(os, ed, em.file(ed->getLocation()));
    return true;
  }

  bool VisitTypedefNameDecl(TypedefNameDecl *td) {
    if (td->getDeclContext()->isFunctionOrMethod() || td->getDeclContext()->isRecord()) return true;
    // typedef struct P P (or typedef struct {…} P): the type itself, declared by its tag, not a second name of it
    if (const TagDecl *tag = td->getUnderlyingType()->getAsTagDecl())
      if (em.recordName(tag) == em.qname(td)) return true;
    sep();
    em.alias(os, td, em.file(td->getLocation()));
    return true;
  }

  bool VisitRecordDecl(RecordDecl *rd) {
    if (!rd->isThisDeclarationADefinition()) return true;
    if (const auto *cx = dyn_cast<CXXRecordDecl>(rd); cx && cx->isLambda()) return true;
    sep();
    em.record(os, rd, em.file(rd->getLocation()));
    return true;
  }

  void sep() {
    if (!first) os << ",\n";
    first = false;
    em.expansionIds.clear();
  }

  Emitter &em;
  llvm::raw_ostream &os;
  bool first = true;
};

class Consumer : public SemaConsumer {
public:
  Consumer(std::string root, Preprocessor &pp) : root(std::move(root)), pp(pp) {}
  void InitializeSema(Sema &s) override {
    if (s.getLangOpts().CPlusPlus) return;
    standIns = new StandIns(s.getASTContext(), pp, facts, made);
    s.addExternalSource(standIns.get());
  }
  void HandleTranslationUnit(ASTContext &ctx) override {
    Emitter em(ctx, pp, root);
    em.made = made;
    em.facts = &facts;
    if (facts.erred) Names(em).TraverseDecl(ctx.getTranslationUnitDecl());
    llvm::raw_ostream &os = llvm::outs();
    os << "{\"emitter\":\"okemit/1\",\"decls\":[\n";
    Visitor v(em, os);
    v.TraverseDecl(ctx.getTranslationUnitDecl());
    os << "\n]";
    em.ppFacts(os, facts);
    em.swallowed(os, facts);
    os << "}\n";
  }
  std::string root;
  Preprocessor &pp;
  PPFacts facts;
  llvm::DenseSet<const Decl *> made;
  llvm::IntrusiveRefCntPtr<StandIns> standIns;
};

class Action : public PluginASTAction {
public:
  std::unique_ptr<ASTConsumer> CreateASTConsumer(CompilerInstance &ci, llvm::StringRef) override {
    auto c = std::make_unique<Consumer>(root, ci.getPreprocessor());
    std::vector<std::string> dirs = {root, ci.getHeaderSearchOpts().ResourceDir};
    if (!stub.empty()) dirs.push_back(stub);
    // the checkout's own directories are given relative to it (config.go, relative); an absolute one is the compiler's or the user's
    for (const HeaderSearchOptions::Entry &e : ci.getHeaderSearchOpts().UserEntries) dirs.push_back(e.Path);
    llvm::IntrusiveRefCntPtr<Files> disk(new Files(&ci.getFileManager().getVirtualFileSystem(), std::move(dirs)));
    ci.getFileManager().setVirtualFileSystem(disk);
    ci.getPreprocessor().addPPCallbacks(std::make_unique<Recorder>(c->facts, ci.getPreprocessor(), root, stub, disk));
    PPFacts *f = &c->facts;
    SourceManager *sm = &ci.getSourceManager();
    const bool parts = !ci.getLangOpts().CPlusPlus;
    tok::TokenKind prev = tok::unknown;
    ci.getPreprocessor().setTokenWatcher([f, sm, parts, prev](const Token &t) mutable {
      if (parts && !t.isAnnotation()) {
        const IdentifierInfo *ii = t.isLiteral() ? nullptr : t.getIdentifierInfo();
        if (t.is(tok::identifier)) f->before[t.getLocation().getRawEncoding()] = prev;
        prev = t.getKind();
        if (!sm->isInSystemHeader(t.getLocation())) {
          std::pair<FileID, unsigned> at = sm->getDecomposedExpansionLoc(t.getLocation());
          std::vector<Tok> &v = f->tokens[at.first];
          if (v.empty() || v.back().off <= at.second) v.push_back({at.second, t.getKind(), ii});
        }
      }
      if (!f->erred || !t.is(tok::identifier) || !t.getIdentifierInfo()) return;
      std::pair<FileID, unsigned> at = sm->getDecomposedExpansionLoc(t.getLocation());
      f->named[at.first].push_back({at.second, t.getIdentifierInfo()});
    });
    DiagnosticsEngine &de = ci.getDiagnostics();
    DiagnosticConsumer *cur = de.getClient();
    std::unique_ptr<DiagnosticConsumer> owned = de.takeClient();
    de.setClient(new ErrorRecorder(cur, std::move(owned), c->facts), true);
    return c;
  }
  bool ParseArgs(const CompilerInstance &ci, const std::vector<std::string> &args) override {
    for (const std::string &a : args) {
      if (llvm::StringRef(a).startswith("root=")) root = a.substr(5);
      if (llvm::StringRef(a).startswith("stub=")) stub = a.substr(5);
    }
    if (root.empty()) {
      ci.getDiagnostics().Report(ci.getDiagnostics().getCustomDiagID(DiagnosticsEngine::Error, "okemit: root= is required"));
      return false;
    }
    return true;
  }
  ActionType getActionType() override { return ReplaceAction; }
  std::string root;
  std::string stub; // a directory of this run's own for the empty files of absent includes (Recorder)
};

} // namespace

static FrontendPluginRegistry::Add<Action> X("okemit", "emit the checked tree of the code under the checkout root");
