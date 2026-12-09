// Words for what ffprobe reports: codec names, HDR kinds, channel
// counts, language tags.

const videoCodecs: Record<string, string> = {
  hevc: "HEVC",
  h264: "H.264",
  av1: "AV1",
  vp9: "VP9",
  mpeg2video: "MPEG-2",
  mpeg4: "MPEG-4",
  vc1: "VC-1",
  msmpeg4v3: "DivX 3",
  wmv3: "WMV",
};

const audioCodecs: Record<string, string> = {
  truehd: "TrueHD",
  eac3: "Dolby Digital Plus",
  ac3: "Dolby Digital",
  dts: "DTS",
  flac: "FLAC",
  aac: "AAC",
  opus: "Opus",
  mp3: "MP3",
  mp2: "MP2",
  vorbis: "Vorbis",
  pcm_s16le: "PCM",
  pcm_s24le: "PCM",
  pcm_bluray: "PCM",
};

const subtitleCodecs: Record<string, string> = {
  subrip: "SRT",
  ass: "ASS",
  ssa: "SSA",
  webvtt: "WebVTT",
  mov_text: "Text",
  hdmv_pgs_subtitle: "PGS",
  dvd_subtitle: "VobSub",
  dvb_subtitle: "DVB",
  eia_608: "Closed captions",
};

const hdrKinds: Record<string, string> = {
  dv: "Dolby Vision",
  hdr10: "HDR10",
  hlg: "HLG",
};

export function videoCodecLabel(codec: string): string {
  return videoCodecs[codec] ?? codec.toUpperCase();
}

export function subtitleCodecLabel(codec: string): string {
  return subtitleCodecs[codec] ?? codec.toUpperCase();
}

export function hdrLabel(hdr: string): string {
  return hdrKinds[hdr] ?? hdr;
}

/** 1 → "Mono", 6 → "5.1"; other counts as "N ch". */
export function channelsLabel(channels: number): string {
  switch (channels) {
    case 0:
      return "";
    case 1:
      return "Mono";
    case 2:
      return "Stereo";
    case 6:
      return "5.1";
    case 7:
      return "6.1";
    case 8:
      return "7.1";
    default:
      return `${channels} ch`;
  }
}

/** "TrueHD Atmos 7.1", "DTS-HD MA 5.1", "AAC Stereo". */
export function audioLabel(
  codec: string,
  profile: string | undefined,
  channels: number,
  atmos: boolean,
): string {
  // DTS says which DTS only in its profile.
  let name =
    codec === "dts" && profile
      ? profile.replace(" + DTS:X", ":X")
      : (audioCodecs[codec] ?? codec.toUpperCase());
  if (atmos) name += " Atmos";
  const ch = channelsLabel(channels);
  return ch ? `${name} ${ch}` : name;
}

/** 7824768 → "2h 10m"; under an hour "42m"; under a minute "35s". */
export function durationLabel(ms: number): string {
  if (!ms || ms <= 0) return "";
  const totalMinutes = Math.round(ms / 60_000);
  if (totalMinutes < 1) return `${Math.max(1, Math.round(ms / 1000))}s`;
  const h = Math.floor(totalMinutes / 60);
  const m = totalMinutes % 60;
  return h > 0 ? `${h}h ${m}m` : `${m}m`;
}

/** Bits per second → "88.7 Mb/s", "640 kb/s". */
export function bitrateLabel(bps: number): string {
  if (!bps || bps <= 0) return "";
  if (bps >= 1_000_000)
    return `${parseFloat((bps / 1_000_000).toFixed(1))} Mb/s`;
  return `${Math.round(bps / 1000)} kb/s`;
}

// Matroska writes the older three-letter codes for these languages.
const oldCodes: Record<string, string> = {
  fre: "fr",
  ger: "de",
  chi: "zh",
  cze: "cs",
  dut: "nl",
  gre: "el",
  ice: "is",
  per: "fa",
  rum: "ro",
  slo: "sk",
  wel: "cy",
  alb: "sq",
  arm: "hy",
  baq: "eu",
  bur: "my",
  geo: "ka",
  mac: "mk",
  mao: "mi",
  may: "ms",
  tib: "bo",
};

let names: Intl.DisplayNames | undefined;

/** "eng" → "English". An unknown tag is shown as written. */
export function languageLabel(tag: string): string {
  if (!tag) return "Unknown";
  if (tag === "zxx") return "No language";
  if (tag === "mul") return "Multiple";
  try {
    names ??= new Intl.DisplayNames(["en"], {
      type: "language",
      fallback: "none",
    });
    const name = names.of(oldCodes[tag] ?? tag);
    if (name) return name;
  } catch {
    // Not a well-formed tag.
  }
  return tag;
}

/** "English, French +3" for a list of tags, showing at most `max`. */
export function languageList(tags: string[], max = 2): string {
  const shown = tags.slice(0, max).map(languageLabel).join(", ");
  return tags.length > max ? `${shown} +${tags.length - max}` : shown;
}

/** "Heat (1995)", or "The Wire (2002) · S01E02 · The Detail" for an episode. */
export function trackedAs(f: {
  owner_title?: string;
  owner_year?: number;
  season?: number;
  episode?: number;
  episode_title?: string;
}): string {
  if (!f.owner_title) return "";
  const parts = [
    f.owner_year ? `${f.owner_title} (${f.owner_year})` : f.owner_title,
  ];
  if (f.season !== undefined && f.episode !== undefined) {
    const two = (n: number) => String(n).padStart(2, "0");
    parts.push(`S${two(f.season)}E${two(f.episode)}`);
    if (f.episode_title) parts.push(f.episode_title);
  }
  return parts.join(" · ");
}

/** The small tag on a video its library's app has no record of: "Not in Prism". */
export function notInLabel(sourceName: string | undefined): string {
  if (!sourceName) return "Not in Pilot or Prism";
  return `Not in ${sourceName.charAt(0).toUpperCase()}${sourceName.slice(1)}`;
}
