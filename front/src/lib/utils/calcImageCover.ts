export interface ImageCover {
    cropX: number;
    cropY: number;
    width: number;
    height: number;
    scale: number;
}

/**
 * Cover: заполняет рамку целиком, обрезая лишнее по центру.
 * width/height — видимая область исходника, scale — масштаб до размера рамки.
 */
export function calcImageCover(
    imageWidth: number,
    imageHeight: number,
    frameWidth: number,
    frameHeight: number,
): ImageCover {
    if (imageWidth <= 0 || imageHeight <= 0 || frameWidth <= 0 || frameHeight <= 0) {
        return {
            cropX: 0,
            cropY: 0,
            width: Math.max(imageWidth, 0),
            height: Math.max(imageHeight, 0),
            scale: 0,
        };
    }

    const frameRatio = frameWidth / frameHeight;

    // Картинка шире рамки — обрезаем бока, иначе — верх и низ.
    const isWider = imageWidth / imageHeight > frameRatio;
    const width = isWider ? imageHeight * frameRatio : imageWidth;
    const height = isWider ? imageHeight : imageWidth / frameRatio;

    return {
        cropX: (imageWidth - width) / 2,
        cropY: (imageHeight - height) / 2,
        width,
        height,
        scale: frameWidth / width,
    };
}
