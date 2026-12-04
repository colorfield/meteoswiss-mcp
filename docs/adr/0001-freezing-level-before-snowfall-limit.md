# Freezing level before snowfall limit

MeteoSwiss local forecasts (`ogd-local-forecasting`) carry the freezing level per forecast point (`zprfr0hs`), but no snowfall limit. The snowfall limit (`SNOWLMT`) only exists in the ICON-CH1/CH2 numerical weather models, as GRIB2 on an icosahedral grid kept for 24 hours. The first version therefore exposes the freezing level, named as such, and does not estimate a snowfall limit from it. The snowfall limit from ICON is planned for a later version.

## Considered Options

- **ICON `SNOWLMT` from GRIB2**: the real quantity, but decoding compressed GRIB2 and mapping the native grid to places is a large first step for a learning project.
- **Freezing level from local forecasts**: simple, per forecast point, already in the data the forecast tool uses. Chosen.
- **Snowfall limit estimated as freezing level minus a fixed offset**: rejected; the offset depends on the weather situation, and the result would look authoritative while being a guess.
