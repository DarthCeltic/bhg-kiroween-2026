import classicArtwork from "../../assets/brand/seasons/bhg-classic.png";
import halloweenArtwork from "../../assets/brand/seasons/bhg-halloween-mist.png";
import veteransArtwork from "../../assets/brand/seasons/bhg-veterans-bolt.png";
import thanksgivingArtwork from "../../assets/brand/seasons/bhg-thanksgiving-autumn.png";
import christmasArtwork from "../../assets/brand/seasons/bhg-christmas-evergreen.png";

export type SeasonalArtworkId = "core" | "halloween" | "veterans" | "thanksgiving" | "christmas";

// The private candidate uses the tracked PNG masters directly; distribution rights are documented separately.
export const SEASONAL_ARTWORK: Record<SeasonalArtworkId, string> = {
  core: classicArtwork,
  halloween: halloweenArtwork,
  veterans: veteransArtwork,
  thanksgiving: thanksgivingArtwork,
  christmas: christmasArtwork,
};
