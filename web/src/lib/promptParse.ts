// promptParse: reads a permission dialog off an agent's screen text so the dialog card can show it
// as a prompt (Jeff, 2026-12-09: "Permission prompts should be nicer") instead of the raw dump of
// box borders, dash rules and key hints. It finds the dialog (the last rule or box above the
// numbered options), and splits what is between its heading and its question into the command or
// file (a code block), a description, and notes (a hook or guard explaining why it asks). The
// options themselves come from the server's parse (ScreenDialog.options), which is what a press is
// checked against; this only reads the text around them.
//
// It returns null whenever the screen does not read surely as one dialog; the card then shows the
// raw screen as before, so no dialog becomes unanswerable because of this parser.

export interface ParsedPrompt {
  /** The tool asked about, short: "Bash", "Edit", "Write", "Read", "Fetch", "MCP", "Command". */
  tool: string;
  /** The heading the agent drew ("Bash command", "Edit file"); "" when it drew none. */
  heading: string;
  /** The file the call touches, when there is one (Edit, Write, Read). */
  file: string;
  /** The command, diff or call, dedented; "" when there is none. */
  code: string;
  /** "diff" when code is a line-numbered diff; "command" for a shell command; "text" otherwise. */
  codeKind: "diff" | "command" | "text";
  /** What the agent says the call is for ("Push the head-loss branch for review"). */
  description: string;
  /** Messages from a hook, guard or rule saying why this needs asking: shown as warnings. */
  notes: string[];
  /** The question, on one line ("Do you want to proceed?"). */
  question: string;
}

const optionLine = /^\s*(?:[❯›>▶]\s*)?(\d+)[.)]\s+\S/;
const ruleLine = /^\s*[─━—–\-═]{8,}\s*$/;
const boxTop = /^\s*╭/;
const boxBottom = /^\s*╰/;
// A hook's or guard's message: only ever looked for outside the call's own lines (see below).
const noteHint = /\b(hook|guard|requires? (approval|confirmation)|not allowed|denied)\b/i;
// A Bash call's description, as Claude prints it under the command: a sentence of plain words,
// "Push the head-loss branch for review". Strict on purpose: a command line it took would be
// shown as prose, outside the code block that is checked for risk.
const proseLine = /^[A-Z][a-z]+(?:[ ,'’()-]+[A-Za-z0-9'’.,()/-]+)+\.?$/;

/** Strip box-drawing borders (nested ones too) from each line, keeping the content's indent. */
function unbox(lines: string[]): string[] {
  return lines.map((line) => {
    let out = line.replace(/\s+$/, "");
    // Peel │ … │ pairs from outside in.
    for (;;) {
      const match = /^(\s*)[│┃]\s?(.*?)\s*[│┃]?\s*$/.exec(out);
      if (!match) break;
      out = (match[1] ?? "") + (match[2] ?? "");
    }
    return out.replace(/\s+$/, "");
  });
}

/** Lines that are only borders, rules or box corners. */
function isFrame(line: string): boolean {
  return ruleLine.test(line) || /^\s*[╭╮╰╯┌┐└┘─━│┃\s]+$/.test(line) && /[╭╮╰╯┌┐└┘─━]/.test(line);
}

function dedent(lines: string[]): string[] {
  const indents = lines.filter((line) => line.trim()).map((line) => /^\s*/.exec(line)![0].length);
  const cut = indents.length ? Math.min(...indents) : 0;
  return lines.map((line) => line.slice(cut));
}

/** Split lines into paragraphs at blank lines. */
function paragraphs(lines: string[]): string[][] {
  const out: string[][] = [];
  let current: string[] = [];
  for (const line of lines) {
    if (!line.trim()) {
      if (current.length) out.push(current);
      current = [];
    } else current.push(line);
  }
  if (current.length) out.push(current);
  return out;
}

const tools: Array<[RegExp, string]> = [
  [/^bash\b|shell command/i, "Bash"],
  [/^edit\b|^update\b|make this edit/i, "Edit"],
  [/^(write|create)\b/i, "Write"],
  [/^read\b/i, "Read"],
  [/fetch/i, "Fetch"],
  [/^tool use|^mcp\b/i, "MCP"],
];

function toolOf(heading: string, question: string): string {
  for (const [pattern, name] of tools) if (pattern.test(heading)) return name;
  if (/make this edit|create /i.test(question)) return "Edit";
  if (/run the following command|run this command/i.test(question)) return "Command";
  const word = /^[A-Za-z][\w-]*/.exec(heading)?.[0];
  return word ?? "Tool";
}

const looksLikePath = (line: string) => /^[~./\w-]*[\w-]+\/?[\w.-]*\.[\w]+$|^[~.]?\/[\S]+$/.test(line.trim()) && !/\s/.test(line.trim());
const diffLine = /^\s*\d+\s*[-+ ]?\s/;

/**
 * Read the permission dialog on `text`, or null when it does not read surely. `optionCount` is
 * how many options the server found; when given, the screen must show at least as many.
 */
export function parsePrompt(text: string, optionCount?: number): ParsedPrompt | null {
  const raw = text.replace(/\r/g, "").split("\n");
  const lines = unbox(raw);

  // The options: the last run of numbered lines starting at "1.".
  let first = -1;
  for (let i = lines.length - 1; i >= 0; i--) {
    const match = optionLine.exec(lines[i]!);
    if (match && match[1] === "1") {
      first = i;
      break;
    }
  }
  if (first < 0) return null;
  if (optionCount !== undefined) {
    const shown = lines.slice(first).filter((line) => optionLine.test(line)).length;
    if (shown < optionCount || optionCount === 0) return null;
  }

  // The dialog's top: the nearest rule or box top above the options (a boxed dialog's own top).
  let top = -1;
  for (let i = first - 1; i >= 0; i--) {
    const line = raw[i] ?? "";
    if (ruleLine.test(line) || boxTop.test(line)) {
      // A nested box (Edit's diff) starts with the outer box's │, so it never matches here.
      top = i;
      break;
    }
    if (boxBottom.test(line)) return null; // the options are not inside the last box drawn
  }

  // The question: the nearest line above the options ending in "?". Without a rule (Codex), the
  // dialog starts at a "Would you like…?" or "Do you want…?" line instead.
  let question = -1;
  // Codex opens its dialog with "Would you like to …?" and puts the call below it.
  for (let i = first - 1; i > top && i >= first - 40; i--) {
    if (/^\s*would you like\b.*\?\s*$/i.test(lines[i]!)) {
      top = -1;
      break;
    }
  }
  for (let i = first - 1; i > top; i--) {
    if (/\?\s*$/.test(lines[i]!)) {
      question = i;
      break;
    }
  }
  let body: string[];
  let heading = "";
  if (top < 0) {
    let opener = -1;
    for (let i = first - 1; i >= Math.max(0, first - 40); i--) {
      if (/^\s*(would you like|do you want|allow|may i)\b.*\?\s*$/i.test(lines[i]!)) {
        opener = i;
        break;
      }
    }
    if (opener < 0) return null;
    question = opener;
    body = lines.slice(opener + 1, first);
  } else {
    if (question < 0) return null;
    const inside = lines.slice(top + 1, question).filter((line) => !isFrame(line));
    const firstText = inside.findIndex((line) => line.trim());
    if (firstText >= 0) {
      heading = inside[firstText]!.trim();
      body = inside.slice(firstText + 1);
    } else body = [];
  }
  const questionText = lines[question]!.trim();
  if (!questionText) return null;

  const tool = toolOf(heading, questionText);
  // No footer filtering here: the key hints sit below the options, and a filter run over the body
  // would drop a command line that happens to say "press enter" or "ctrl+c".
  const paras = paragraphs(body);
  let file = "";
  let code = "";
  let codeKind: ParsedPrompt["codeKind"] = "text";
  let description = "";
  const notes: string[] = [];
  const extra: string[] = [];

  // Codex: "Reason: …", "Environment: …", "$ command".
  const dollar = paras.findIndex((para) => /^\s*\$\s/.test(para[0]!));
  if (dollar >= 0) {
    const para = dedent(paras[dollar]!);
    code = para.map((line, index) => (index === 0 ? line.replace(/^\$\s/, "") : line)).join("\n");
    codeKind = "command";
    for (const [index, para2] of paras.entries()) {
      if (index === dollar) continue;
      const joined = para2.map((line) => line.trim()).join(" ");
      const reason = /^reason:\s*(.*)$/i.exec(joined);
      if (reason) description = reason[1]!;
      else if (/^environment:/i.test(joined)) continue;
      else if (noteHint.test(joined)) notes.push(joined);
      else extra.push(joined);
    }
  } else if (paras.length > 0 && (tool === "Edit" || tool === "Write" || tool === "Read" || paras[0]!.slice(1).some((line) => diffLine.test(line)))) {
    const [main, ...rest] = paras;
    const block = dedent(main!);
    if (looksLikePath(block[0]!)) {
      file = block[0]!.trim();
      const restOfBlock = block.slice(1);
      const after = rest.length && rest[0]!.every((line) => diffLine.test(line)) ? dedent(rest.shift()!) : [];
      const lines2 = [...restOfBlock, ...after];
      code = dedent(lines2).join("\n");
      codeKind = lines2.length && lines2.every((line) => diffLine.test(line)) ? "diff" : "text";
    } else {
      code = block.join("\n");
      codeKind = block.every((line) => diffLine.test(line)) ? "diff" : "text";
    }
    for (const para of rest) {
      const joined = para.map((line) => line.trim()).join(" ");
      if (noteHint.test(joined)) notes.push(joined);
      else extra.push(joined);
    }
  } else if (paras.length > 0) {
    // Bash (or any other call): every line of the body is the call, blank lines included, except
    // trailing paragraphs drawn left of the call's own indent (a hook's or guard's message is) and
    // a description line. Nothing inside the call is ever moved out of it.
    const indentOf = (line: string) => /^\s*/.exec(line)![0].length;
    let end = body.length;
    while (end > 0 && !body[end - 1]!.trim()) end--;
    let start = 0;
    while (start < end && !body[start]!.trim()) start++;
    const callIndent = indentOf(body[start]!);
    const trailing: string[][] = [];
    for (;;) {
      // The last paragraph of body[start, end).
      let from = end;
      while (from > start && body[from - 1]!.trim()) from--;
      if (from <= start) break; // the call's own first paragraph is never taken
      const para = body.slice(from, end);
      if (!para.every((line) => indentOf(line) < callIndent)) break;
      trailing.unshift(para);
      end = from;
      while (end > start && !body[end - 1]!.trim()) end--;
    }
    let call = body.slice(start, end);
    const last = call[call.length - 1]!.trim();
    // An odd number of quotes before the last line means that line closes a string: it is the call's.
    const quotesBefore = call.slice(0, -1).join("\n");
    const openQuote = (quotesBefore.match(/'/g)?.length ?? 0) % 2 === 1 || (quotesBefore.match(/"/g)?.length ?? 0) % 2 === 1;
    if (call.length > 1 && !openQuote && proseLine.test(last) && !call.some((line) => line.includes("<<")) && !/[\\|&]\s*$/.test(call[call.length - 2]!)) {
      description = last;
      call = call.slice(0, -1);
    }
    code = dedent(call).join("\n").replace(/\n+$/, "");
    codeKind = tool === "Bash" ? "command" : "text";
    for (const para of trailing) {
      const joined = para.map((line) => line.trim()).join(" ");
      if (noteHint.test(joined)) notes.push(joined);
      else extra.push(joined);
    }
  }
  if (extra.length) description = [description, ...extra].filter(Boolean).join(" ");
  if (!code && !heading && !description) return null;

  return { tool, heading, file, code, codeKind, description, notes, question: questionText };
}

/** An option's label without the key hint the agent prints after it ("(esc)", "(shift+tab)", "(y)"). */
export function cleanOptionLabel(label: string): string {
  return label.replace(/\s*\((esc|shift\+tab|[a-z])\)\s*$/i, "").trim();
}

/** The option an ordinary "yes, this once" is: the first one starting "Yes" that is not risky. */
export function safeYesIndex(labels: string[], risky: (label: string) => boolean): number {
  return labels.findIndex((label) => /^\s*yes\b/i.test(label) && !/don'?t ask|always|all\b|session/i.test(label) && !risky(label));
}
