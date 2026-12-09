import { describe, expect, it } from "vitest";
import {
  audioLabel,
  bitrateLabel,
  channelsLabel,
  durationLabel,
  languageLabel,
  languageList,
  notInLabel,
  trackedAs,
  videoCodecLabel,
} from "./media";

describe("media labels", () => {
  it("names codecs and channels", () => {
    expect(videoCodecLabel("hevc")).toBe("HEVC");
    expect(videoCodecLabel("somenewcodec")).toBe("SOMENEWCODEC");
    expect(channelsLabel(8)).toBe("7.1");
    expect(channelsLabel(4)).toBe("4 ch");
    expect(audioLabel("truehd", "Dolby TrueHD + Dolby Atmos", 8, true)).toBe(
      "TrueHD Atmos 7.1",
    );
    expect(audioLabel("dts", "DTS-HD MA", 6, false)).toBe("DTS-HD MA 5.1");
    expect(audioLabel("dts", "DTS-HD MA + DTS:X", 8, false)).toBe(
      "DTS-HD MA:X 7.1",
    );
    expect(audioLabel("aac", undefined, 2, false)).toBe("AAC Stereo");
    expect(audioLabel("flac", "", 0, false)).toBe("FLAC");
  });

  it("formats length and bitrate", () => {
    expect(durationLabel(7_824_768)).toBe("2h 10m");
    expect(durationLabel(42 * 60_000)).toBe("42m");
    expect(durationLabel(20_000)).toBe("20s");
    expect(durationLabel(0)).toBe("");
    expect(bitrateLabel(88_663_729)).toBe("88.7 Mb/s");
    expect(bitrateLabel(640_000)).toBe("640 kb/s");
    expect(bitrateLabel(0)).toBe("");
  });

  it("names languages, including the old three-letter codes", () => {
    expect(languageLabel("eng")).toBe("English");
    expect(languageLabel("fre")).toBe("French");
    expect(languageLabel("chi")).toBe("Chinese");
    expect(languageLabel("zxx")).toBe("No language");
    expect(languageLabel("")).toBe("Unknown");
    expect(languageLabel("qqq")).toBe("qqq");
    expect(languageList(["eng", "fre", "ger", "spa"])).toBe(
      "English, French +2",
    );
    expect(languageList(["eng"])).toBe("English");
  });

  it("says what a file is tracked as", () => {
    expect(trackedAs({ owner_title: "Heat", owner_year: 1995 })).toBe(
      "Heat (1995)",
    );
    expect(
      trackedAs({
        owner_title: "The Wire",
        owner_year: 2002,
        season: 1,
        episode: 2,
        episode_title: "The Detail",
      }),
    ).toBe("The Wire (2002) · S01E02 · The Detail");
    expect(trackedAs({ owner_title: "Specials", season: 0, episode: 12 })).toBe(
      "Specials · S00E12",
    );
    expect(trackedAs({})).toBe("");
  });

  it("names the app a video is missing from", () => {
    expect(notInLabel("prism")).toBe("Not in Prism");
    expect(notInLabel("Pilot")).toBe("Not in Pilot");
    expect(notInLabel(undefined)).toBe("Not in Pilot or Prism");
  });
});
