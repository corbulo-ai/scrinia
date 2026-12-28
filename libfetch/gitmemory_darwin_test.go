package libfetch

// pastGitMemory is what git says when it asks for more memory than it is given: it refuses itself, before it asks the kernel.
const pastGitMemory = "attempting to allocate 1073741825 over limit"
