// A file of its own, so that it does not count in the first load.
import tile from "../../../../docs/brand/tile-small.svg?no-inline";

interface Props {
    size?: number;
    /** Its name is beside it already. */
    named?: boolean;
}

/** Platypus's mark on its tile, for the dark grounds of the UI. */
export default function Brand({ size = 24, named = false }: Props) {
    return <img src={tile} alt={named ? "" : "Platypus"} width={size} height={size} className="shrink-0" />;
}
