// Shared vocabulary for the studio, collections and assistant starters.
export const OUTCOMES = [
  { id: "article", label: "Article", prompt: "Write an article from the selected evidence, with editable source, citations and the final checks." },
  { id: "thread", label: "Thread, post or newsletter", prompt: "Use the short-form skill to make a thread, post or newsletter from the selected evidence. Follow the requested format and audience." },
  { id: "report", label: "Report or digest", prompt: "Use the report skill to make a cited report or period digest. Distinguish recorded activity from confirmed hours worked." },
  { id: "teaching", label: "Tutorial or course", prompt: "Use the teaching skill to explain the supported procedure, prerequisites, exercises and checks from these sources." },
  { id: "slides", label: "Slides", prompt: "Make an editable presentation and a self-contained HTML deck, with speaker notes, cited evidence and actual render inspection." },
  { id: "lessons", label: "Lessons or skill proposal", prompt: "Use the lessons skill to find repeated workflows, corrections, reversals and loops across distinct sessions. Cite supporting and contrary evidence, exclude one-off facts, and draft a reusable skill with success checks." },
  { id: "replay", label: "Session replay", prompt: "Export the selected evidence as a normalised replay; display recorded commands without executing them." },
  { id: "video", label: "Narrated video", prompt: "Use the media workflow to make editable slides, script and notes, obtain real narration from a declared speech tool, and render through the documented local video contract. Retain capability gaps explicitly." },
  { id: "visual", label: "Image or diagram", prompt: "Use the media skill for a cited Mermaid diagram or an explicitly generated illustration. Label assumptions and generated versus recorded assets, then render/decode and inspect the actual file." },
  { id: "long-form", label: "Long-form document", prompt: "Develop the long-form document from the selected sources, preserving existing chapters and editable files." },
  { id: "investigation", label: "Investigation", prompt: "Investigate the selected sources beyond their opening sample; include later corrections, outcomes, exact evidence references and remaining uncertainty." },
  { id: "context-pack", label: "Context pack", prompt: "Build a privacy-aware, budgeted context pack from the selected evidence." },
  { id: "skill-bundle", label: "Skill bundle", prompt: "Package a selected validated skill with the source collection." },
  { id: "flow-bundle", label: "Flow bundle", prompt: "Package a structured flow intent with proof gates and rollback." },
  { id: "corpus", label: "Corpus export", prompt: "Export stable, deterministic corpus splits with consent and redaction manifests." },
];

export function collectionContext(info) {
  return { kind: "collection", label: info.path, text: `Selected collection ${info.path}. Read and verify its retained records with midden collection read/verify ${info.path} before using them (midden_read expects a view ID or tool+session, not a collection path); recorded claims are not independently proven facts.` };
}
